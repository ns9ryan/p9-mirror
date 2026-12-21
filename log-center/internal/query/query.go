package query

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"
)

type Event struct {
	CatalogID      int64           `json:"catalogId,string,omitempty"`
	ActionName     string          `json:"actionName,omitempty"`
	Display        *Display        `json:"display,omitempty"`
	DescriptionKey string          `json:"descriptionKey,omitempty"`
	ActorAccount   string          `json:"actorAccount,omitempty"`
	FailReason     string          `json:"failReason,omitempty"`
	ActorType      string          `json:"actorType,omitempty"`
	DeviceType     string          `json:"deviceType,omitempty"`
	SessionID      string          `json:"sessionId,omitempty"`
	UDID           string          `json:"udid,omitempty"`
	Location       json.RawMessage `json:"location,omitempty"`
	Login          json.RawMessage `json:"login,omitempty"`
	Behavior       json.RawMessage `json:"behavior,omitempty"`
	EventID        int64           `json:"eventId,string"`
	EventType      string          `json:"eventType"`
	SiteCode       string          `json:"operatorCode"`
	TraceID        string          `json:"traceId"`
	Source         string          `json:"service"`
	Status         string          `json:"status"`
	EventTime      time.Time       `json:"eventTime"`
	Realm          string          `json:"realm,omitempty"`
	ActorID        string          `json:"actorId,omitempty"`
	MenuCode       string          `json:"menuCode,omitempty"`
	ModuleCode     string          `json:"moduleCode,omitempty"`
	ActionKey      string          `json:"actionKey,omitempty"`
	IP             string          `json:"ip,omitempty"`
	DurationMS     int64           `json:"durationMs"`
	Target         *Target         `json:"target,omitempty"`
	BeforeSnapshot json.RawMessage `json:"before_snapshot,omitempty"`
	AfterSnapshot  json.RawMessage `json:"after_snapshot,omitempty"`

	ChangeDescription string `json:"changeDescription,omitempty"`
	displayRules      json.RawMessage
}

type Target struct {
	Type string `json:"type"`
	ID   string `json:"id"`
}

type Filter struct {
	From, To                                          time.Time
	SiteCode, ActorID, TargetID, Status, TraceID      string
	Realm, EventType, MenuCode, ModuleCode, ActionKey string
	Account, ClientIP, UDID                           string
	EventID, CatalogID                                int64
	Page, Size                                        int
}

type Page struct {
	Items    []Event `json:"items"`
	Page     int     `json:"page"`
	PageSize int     `json:"pageSize"`
	HasMore  bool    `json:"hasMore"`
}

var ErrNotFound = errors.New("audit event not found")

type Store interface {
	List(context.Context, Filter) (Page, error)
	Get(context.Context, int64, string) (Event, error)
}

type DB interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

type Doris struct{ DB DB }

type Postgres struct{ DB DB }

const (
	operatorColumn    = "operator_code"
	auditEventColumns = ",event_type,source,trace_id,outcome,payload,before_snapshot,after_snapshot,menu_code,module_code,action_key"
)

func where(filter Filter) (string, []any) {
	return buildWhere(filter, false)
}

func buildWhere(filter Filter, postgres bool) (string, []any) {
	var predicates []string
	var args []any
	add := func(predicate string, value any) {
		predicates = append(predicates, predicate)
		args = append(args, value)
	}
	timeColumn := "event_time"
	timeValue := func(t time.Time) any { return formatTime(t) }
	jsonField := func(key string) string { return "get_json_string(payload, '$.audit." + key + "')" }
	targetField := jsonField("target.id")
	if postgres {
		// 软删除仅适用于 PostgreSQL，本条件不影响 Doris 副本。
		predicates = append(predicates, "deleted_at IS NULL")
		timeColumn = "occurred_at"
		timeValue = func(t time.Time) any { return t.UTC() }
		jsonField = func(key string) string { return "payload->'audit'->>'" + key + "'" }
		targetField = "payload->'audit'->'target'->>'id'"
	}
	if !filter.From.IsZero() {
		add(timeColumn+" >= ?", timeValue(filter.From))
	}
	if !filter.To.IsZero() {
		add(timeColumn+" < ?", timeValue(filter.To))
	}
	switch filter.Realm {
	case "PLATFORM":
		predicates = append(predicates, operatorColumn+" = ''")
	case "OPERATOR":
		predicates = append(predicates, operatorColumn+" <> ''")
	case "AGENT":
		actorType := jsonField("actorType")
		subjectType := "get_json_string(payload, '$.login.subjectType')"
		if postgres {
			subjectType = "payload->'login'->>'subjectType'"
		}
		// 已入库的代理事件曾使用 OPERATOR，仍可按代理身份或登录主体检索。
		predicates = append(predicates, operatorColumn+" <> ''",
			"("+jsonField("realm")+" = 'AGENT' OR ("+jsonField("realm")+" = 'OPERATOR' AND ("+
				actorType+" = 'agent' OR (event_type = 'LOGIN' AND "+subjectType+" = 'agent'))))")
	case "MEMBER":
		predicates = append(predicates, jsonField("realm")+" = 'MEMBER'")
	}
	if filter.EventType != "" {
		add("event_type = ?", filter.EventType)
	}
	// 分类列为空时再读 payload.audit，兼容仅保存扩展字段的历史记录。
	for _, field := range []struct{ column, key, value string }{
		{"menu_code", "menuCode", filter.MenuCode},
		{"module_code", "moduleCode", filter.ModuleCode},
		{"action_key", "actionKey", filter.ActionKey},
	} {
		if field.value != "" {
			add("COALESCE(NULLIF("+field.column+",''),"+jsonField(field.key)+") = ?", field.value)
		}
	}
	if filter.SiteCode != "" {
		add(operatorColumn+" = ?", filter.SiteCode)
	}
	for _, field := range []struct{ column, legacy, value string }{
		{"actor_id", jsonField("actorId"), filter.ActorID},
		{"target_id", targetField, filter.TargetID},
		{"account", "", filter.Account},
		{"client_ip", jsonField("ip"), filter.ClientIP},
		{"udid", jsonField("udid"), filter.UDID},
	} {
		if field.value == "" {
			continue
		}
		if field.legacy != "" && filter.EventType == "" && field.column != "client_ip" && field.column != "udid" {
			add(field.legacy+" = ?", field.value)
			continue
		}
		expression := "detail_" + field.column
		if field.legacy != "" {
			expression = "COALESCE(" + expression + "," + field.legacy + ")"
		}
		add(expression+" = ?", field.value)
	}
	if filter.Status != "" {
		add("outcome = ?", filter.Status)
	}
	if filter.TraceID != "" {
		add("trace_id = ?", filter.TraceID)
	}
	if filter.CatalogID > 0 {
		add("detail_catalog_id = ?", filter.CatalogID)
	}
	if filter.EventID > 0 {
		add("event_id = ?", filter.EventID)
	}
	if len(predicates) == 0 {
		return "", args
	}
	return " WHERE " + strings.Join(predicates, " AND "), args
}

func formatTime(t time.Time) string {
	return t.UTC().Format("2006-01-02 15:04:05.000000")
}

func (d Doris) List(ctx context.Context, filter Filter) (Page, error) {
	return list(ctx, d.DB, filter, false)
}

func (p Postgres) List(ctx context.Context, filter Filter) (Page, error) {
	return list(ctx, p.DB, filter, true)
}

func list(ctx context.Context, db DB, filter Filter, postgres bool) (Page, error) {
	clause, args := buildWhere(filter, postgres)
	// 多取一条判断是否还有下一页，省去额外的总数查询。
	args = append(args, filter.Size+1, (filter.Page-1)*filter.Size)
	table, timeColumn, detailTable := "audit_events", "event_time", "api_events"
	if postgres {
		table, timeColumn, detailTable = "public.audit_events", "occurred_at", "public.api_events"
	}
	table += " LEFT JOIN (SELECT event_id AS detail_id, operator_code AS detail_site, " + timeColumn +
		" AS detail_time, event_type AS detail_type, actor_id AS detail_actor_id, target_id AS detail_target_id, " +
		"account AS detail_account, client_ip AS detail_client_ip, udid AS detail_udid, catalog_id AS detail_catalog_id, action_name AS detail_action_name FROM " + detailTable +
		") detail ON detail_id = event_id AND detail_site = operator_code AND detail_time = " + timeColumn +
		" AND detail_type = event_type"
	statement := "SELECT event_id," + operatorColumn + "," + timeColumn + auditEventColumns + ",detail_catalog_id,detail_action_name" +
		" FROM " + table + clause +
		" ORDER BY " + timeColumn + " DESC,event_id DESC," + operatorColumn + " LIMIT ? OFFSET ?"
	if postgres {
		parts := strings.Split(statement, "?")
		var numbered strings.Builder
		numbered.WriteString(parts[0])
		for index, part := range parts[1:] {
			numbered.WriteString("$" + strconv.Itoa(index+1))
			numbered.WriteString(part)
		}
		statement = numbered.String()
	}
	rows, err := db.QueryContext(ctx, statement, args...)
	if err != nil {
		return Page{}, err
	}
	defer rows.Close()
	result := Page{Items: []Event{}, Page: filter.Page, PageSize: filter.Size}
	for rows.Next() {
		event, err := scan(rows)
		if err != nil {
			return Page{}, err
		}
		if len(result.Items) == filter.Size {
			result.HasMore = true
			break
		}
		result.Items = append(result.Items, event)
	}
	return result, rows.Err()
}

func (d Doris) Get(ctx context.Context, id int64, site string) (Event, error) {
	page, err := d.List(ctx, Filter{EventID: id, SiteCode: site, Page: 1, Size: 1})

	if err != nil {
		return Event{}, err
	}
	if len(page.Items) == 0 {
		return Event{}, ErrNotFound
	}
	return page.Items[0], nil
}

func scan(rows *sql.Rows) (Event, error) {
	var e Event
	var storedPayload, before, after, menuCode, moduleCode, actionKey, actionName sql.NullString
	var catalogID sql.NullInt64
	if err := rows.Scan(&e.EventID, &e.SiteCode, &e.EventTime, &e.EventType, &e.Source, &e.TraceID, &e.Status, &storedPayload, &before, &after, &menuCode, &moduleCode, &actionKey, &catalogID, &actionName); err != nil {
		return Event{}, err
	}
	e.CatalogID, e.ActionName = catalogID.Int64, actionName.String
	return DecodePayload(e, storedPayload.String, before.String, after.String, menuCode.String, moduleCode.String, actionKey.String), nil
}

// DecodePayload 将事件原文和快照转换为各存储共用的审计查询结果。
func DecodePayload(e Event, storedPayload, before, after, menuCode, moduleCode, actionKey string) Event {
	var payload struct {
		Login    json.RawMessage `json:"login"`
		Behavior json.RawMessage `json:"behavior"`
		Audit    struct {
			DescriptionKey string          `json:"descriptionKey"`
			DisplayKey     string          `json:"displayKey"`
			DisplayRules   json.RawMessage `json:"displayRules"`
			ActorAccount   string          `json:"actorAccount"`
			FailReason     string          `json:"failReason"`
			ActorType      string          `json:"actorType"`
			ClientIP       string          `json:"clientIp"`
			DeviceType     string          `json:"deviceType"`
			SessionID      string          `json:"sessionId"`
			UDID           string          `json:"udid"`
			Location       json.RawMessage `json:"location"`
			Realm          string          `json:"realm"`
			ActorID        string          `json:"actorId"`
			MenuCode       string          `json:"menuCode"`
			ModuleCode     string          `json:"moduleCode"`
			ActionKey      string          `json:"actionKey"`
			IP             string          `json:"ip"`
			DurationMS     int64           `json:"durationMs"`
			Target         *Target         `json:"target"`
		} `json:"audit"`
	}
	// 早期事件的 payload 可能没有 SDK 审计结构。基础字段和快照仍可返回。
	if json.Unmarshal([]byte(storedPayload), &payload) == nil {
		a := payload.Audit
		e.Realm, e.ActorID, e.ActionKey, e.IP, e.DurationMS, e.Target = a.Realm, a.ActorID, a.ActionKey, a.IP, a.DurationMS, a.Target
		e.MenuCode, e.ModuleCode = a.MenuCode, a.ModuleCode
		e.DescriptionKey, e.ActorAccount, e.ActorType = a.DescriptionKey, a.ActorAccount, a.ActorType
		e.FailReason = a.FailReason
		e.DeviceType, e.SessionID, e.UDID, e.Location = a.DeviceType, a.SessionID, a.UDID, a.Location
		e.Login, e.Behavior = payload.Login, payload.Behavior
		if a.ClientIP != "" {
			e.IP = a.ClientIP
		}
		if e.Target != nil && *e.Target == (Target{}) {
			e.Target = nil
		}
	}
	if menuCode != "" {
		e.MenuCode = menuCode
	}
	if moduleCode != "" {
		e.ModuleCode = moduleCode
	}
	if actionKey != "" {
		e.ActionKey = actionKey
	}
	e.EventTime = e.EventTime.UTC()
	if json.Valid([]byte(before)) {
		e.BeforeSnapshot = json.RawMessage(before)
	}
	if json.Valid([]byte(after)) {
		e.AfterSnapshot = json.RawMessage(after)
	}
	if e.CatalogID > 0 {
		e.displayRules = payload.Audit.DisplayRules
		e.Display = buildDisplay(e, payload.Audit.DisplayKey, payload.Audit.DisplayRules)
	}
	return e
}
