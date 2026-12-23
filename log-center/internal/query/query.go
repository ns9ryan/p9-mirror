// 本文件定义审计查询模型并从事件原文恢复响应字段。
package query

import (
	"context"
	"encoding/json"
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

// EventLister 提供审计事件分页查询。
type EventLister interface {
	List(context.Context, Filter) (Page, error)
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
