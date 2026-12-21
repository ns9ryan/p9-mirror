package mongostore

import (
	"context"
	"encoding/json"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"oa.98ent.com/p9/log-center/internal/query"
)

type Store struct {
	Events *mongo.Collection
}

// mongoFilter 使用写入时生成的明细字段筛选，查询范围直接下推到 MongoDB。
func mongoFilter(f query.Filter) bson.M {
	match := bson.M{}
	if f.EventID > 0 {
		match["_id"] = f.EventID
	}
	if f.CatalogID > 0 {
		match["detail.catalog_id"] = f.CatalogID
	}
	period := bson.M{}
	if !f.From.IsZero() {
		period["$gte"] = f.From.UTC()
	}
	if !f.To.IsZero() {
		period["$lt"] = f.To.UTC()
	}
	if len(period) > 0 {
		match["detail.occurred_at"] = period
	}
	if f.Realm == "PLATFORM" {
		match["detail.operator_code"] = ""
	}
	if f.Realm == "OPERATOR" || f.Realm == "AGENT" {
		match["detail.operator_code"] = bson.M{"$ne": ""}
	}
	if f.Realm == "MEMBER" {
		match["detail.realm"] = "MEMBER"
	}
	if f.Realm == "AGENT" {
		// 兼容早期 realm 为 OPERATOR 的代理事件。
		match["$or"] = bson.A{
			bson.M{"detail.realm": "AGENT"},
			bson.M{"detail.realm": "OPERATOR", "detail.actor_type": "agent"},
			bson.M{"detail.realm": "OPERATOR", "detail.event_type": "LOGIN", "detail.subject_type": "agent"},
		}
	}
	if f.SiteCode != "" {
		// 站点授权和 realm 条件同时生效，显式站点不能覆盖平台范围。
		match["$and"] = bson.A{bson.M{"detail.operator_code": f.SiteCode}}
	}
	for _, field := range []struct{ name, value string }{
		{"event_type", f.EventType}, {"outcome", f.Status},
		{"trace_id", f.TraceID}, {"menu_code", f.MenuCode}, {"module_code", f.ModuleCode},
		{"action_key", f.ActionKey}, {"actor_id", f.ActorID}, {"target_id", f.TargetID},
		{"account", f.Account}, {"client_ip", f.ClientIP}, {"udid", f.UDID},
	} {
		if field.value != "" {
			match["detail."+field.name] = field.value
		}
	}
	return match
}

type mongoEvent struct {
	Event  []byte `bson:"event_json"`
	Detail struct {
		CatalogID  int64  `bson:"catalog_id"`
		ActionName string `bson:"action_name"`
	} `bson:"detail"`
}

func (m Store) List(ctx context.Context, filter query.Filter) (query.Page, error) {
	find := options.Find().
		SetSort(bson.D{{Key: "detail.occurred_at", Value: -1}, {Key: "_id", Value: -1}}).
		SetSkip(int64(filter.Page-1) * int64(filter.Size)).
		SetLimit(int64(filter.Size) + 1).
		SetProjection(bson.M{"event_json": 1, "detail.catalog_id": 1, "detail.action_name": 1})
	cursor, err := m.Events.Find(ctx, mongoFilter(filter), find)
	if err != nil {
		return query.Page{}, err
	}
	defer cursor.Close(ctx)

	page := query.Page{Items: []query.Event{}, Page: filter.Page, PageSize: filter.Size}
	for cursor.Next(ctx) {
		if len(page.Items) == filter.Size {
			page.HasMore = true
			break
		}
		var doc mongoEvent
		if err := cursor.Decode(&doc); err != nil {
			return query.Page{}, err
		}
		event, err := doc.decode()
		if err != nil {
			return query.Page{}, err
		}
		page.Items = append(page.Items, event)
	}
	return page, cursor.Err()
}

func (d mongoEvent) decode() (query.Event, error) {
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
		CatalogID: d.Detail.CatalogID, ActionName: d.Detail.ActionName,
	}
	return query.DecodePayload(e, rawJSON(raw.Payload), rawJSON(raw.Before), rawJSON(raw.After),
		raw.MenuCode, raw.ModuleCode, raw.ActionKey), nil
}

func rawJSON(value json.RawMessage) string {
	if string(value) == "null" {
		return ""
	}
	return string(value)
}
