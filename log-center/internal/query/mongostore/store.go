// 本文件负责MongoDB 审计筛选、分页和结果解码。
package mongostore

import (
	"context"
	"encoding/json"
	"time"

	"github.com/xpwu/go-mongodb/fields"
	"github.com/xpwu/go-mongodb/filter"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"oa.98ent.com/p9/log-center/internal/mongomodel"
	"oa.98ent.com/p9/log-center/internal/query"
)

type Store struct {
	Events *mongo.Collection
}

// mongoFilters 用共享 BSON 模型生成站点及审计字段筛选。
// mongoFilters uses fields generated from the BSON document shared with ingestion.
func mongoFilters(f query.Filter) []filter.Filter {
	event := mongomodel.EventColl
	detail := event.DetailF()
	var match []filter.Filter
	if f.EventID > 0 {
		match = append(match, event.IDF().Eq(f.EventID))
	}
	if f.CatalogID > 0 {
		match = append(match, detail.CatalogIDF().Eq(f.CatalogID))
	}
	if !f.From.IsZero() {
		match = append(match, detail.OccurredAtF().Gte(f.From.UTC()))
	}
	if !f.To.IsZero() {
		match = append(match, detail.OccurredAtF().Lt(f.To.UTC()))
	}
	switch f.Realm {
	case "PLATFORM":
		match = append(match, detail.OperatorCodeF().Eq(""))
	case "OPERATOR", "AGENT":
		match = append(match, detail.OperatorCodeF().Ne(""))
	case "MEMBER":
		match = append(match, detail.RealmF().Eq("MEMBER"))
	}
	if f.Realm == "AGENT" {
		// 兼容早期 realm 为 OPERATOR 的代理事件。
		match = append(match, filter.Or(
			detail.RealmF().Eq("AGENT"),
			filter.And(detail.RealmF().Eq("OPERATOR"), detail.ActorTypeF().Eq("agent")),
			filter.And(detail.RealmF().Eq("OPERATOR"), detail.EventTypeF().Eq("LOGIN"), detail.SubjectTypeF().Eq("agent")),
		))
	}
	if f.SiteCode != "" {
		// 站点权限与 realm 条件取交集。
		match = append(match, detail.OperatorCodeF().Eq(f.SiteCode))
	}
	for _, pair := range []struct {
		field fields.StringField
		value string
	}{
		{detail.EventTypeF(), f.EventType}, {detail.OutcomeF(), f.Status},
		{detail.TraceIDF(), f.TraceID}, {detail.MenuCodeF(), f.MenuCode}, {detail.ModuleCodeF(), f.ModuleCode},
		{detail.ActionKeyF(), f.ActionKey}, {detail.ActorIDF(), f.ActorID}, {detail.TargetIDF(), f.TargetID},
		{detail.AccountF(), f.Account}, {detail.ClientIPF(), f.ClientIP}, {detail.UDIDF(), f.UDID},
	} {
		if pair.value != "" {
			match = append(match, pair.field.Eq(pair.value))
		}
	}
	return match
}

// matchDocument 将 MongoDB 条件合并为查询文档，空筛选返回空文档。
func matchDocument(conditions []filter.Filter) bson.D {
	if len(conditions) == 0 {
		return bson.D{}
	}
	return filter.And(conditions...).ToBsonD()
}

// List 在 MongoDB 中按事件时间和 ID 倒序读取审计列表。
func (m Store) List(ctx context.Context, request query.Filter) (query.Page, error) {
	event := mongomodel.EventColl
	detail := event.DetailF()
	find := options.Find().
		SetSort(bson.D{{Key: detail.OccurredAtF().FullName(), Value: -1}, {Key: event.IDF().FullName(), Value: -1}}).
		SetSkip(int64(request.Page-1) * int64(request.Size)).
		SetLimit(int64(request.Size) + 1).
		SetProjection(bson.M{event.EventF().FullName(): 1, detail.CatalogIDF().FullName(): 1, detail.ActionNameF().FullName(): 1})
	cursor, err := m.Events.Find(ctx, matchDocument(mongoFilters(request)), find)
	if err != nil {
		return query.Page{}, err
	}
	defer cursor.Close(ctx)

	page := query.Page{Items: []query.Event{}, Page: request.Page, PageSize: request.Size}
	for cursor.Next(ctx) {
		if len(page.Items) == request.Size {
			page.HasMore = true
			break
		}
		var doc mongomodel.Event
		if err := cursor.Decode(&doc); err != nil {
			return query.Page{}, err
		}
		event, err := decodeEvent(doc)
		if err != nil {
			return query.Page{}, err
		}
		page.Items = append(page.Items, event)
	}
	return page, cursor.Err()
}

// decodeEvent 从 MongoDB 事件快照恢复查询结果。
func decodeEvent(d mongomodel.Event) (query.Event, error) {
	var raw struct {
		EventID    int64           `json:"event_id"`
		EventType  string          `json:"event_type"`
		SiteCode   string          `json:"operator_code"`
		TraceID    string          `json:"trace_id"`
		Source     string          `json:"source"`
		Status     string          `json:"outcome"`
		EventTime  time.Time       `json:"occurred_at"`
		MenuCode   string          `json:"menu_code"`
		ModuleCode string          `json:"module_code"`
		ActionKey  string          `json:"action_key"`
		Payload    json.RawMessage `json:"payload"`
		Before     json.RawMessage `json:"before_snapshot"`
		After      json.RawMessage `json:"after_snapshot"`
	}
	if err := json.Unmarshal(d.Event, &raw); err != nil {
		return query.Event{}, err
	}
	e := query.Event{
		EventID: raw.EventID, EventType: raw.EventType, SiteCode: raw.SiteCode, TraceID: raw.TraceID,
		Source: raw.Source, Status: raw.Status, EventTime: raw.EventTime,
	}
	if d.Detail.CatalogID != nil {
		e.CatalogID = *d.Detail.CatalogID
	}
	if d.Detail.ActionName != nil {
		e.ActionName = *d.Detail.ActionName
	}
	return query.DecodePayload(e, rawJSON(raw.Payload), rawJSON(raw.Before), rawJSON(raw.After),
		raw.MenuCode, raw.ModuleCode, raw.ActionKey), nil
}

// rawJSON 将可选 JSON 载荷转成查询解码使用的字符串。
func rawJSON(value json.RawMessage) string {
	if string(value) == "null" {
		return ""
	}
	return string(value)
}
