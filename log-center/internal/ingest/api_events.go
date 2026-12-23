// 本文件负责审计事件的业务明细提取。
package ingest

import (
	"encoding/json"
	"net/netip"
	"time"
	"unicode/utf8"
)

type apiEvent struct {
	Realm          string          `json:"realm"`
	CatalogID      *int64          `json:"catalog_id"`
	ActionName     *string         `json:"action_name"`
	FailReason     string          `json:"fail_reason"`
	EventID        int64           `json:"event_id"`
	OperatorCode   string          `json:"operator_code"`
	OccurredAt     time.Time       `json:"occurred_at"`
	EventType      string          `json:"event_type"`
	TraceID        string          `json:"trace_id"`
	Outcome        string          `json:"outcome"`
	ActorID        string          `json:"actor_id"`
	ActorAccount   string          `json:"actor_account"`
	ActorType      string          `json:"actor_type"`
	ActionKey      *string         `json:"action_key"`
	DescriptionKey string          `json:"description_key"`
	MenuCode       *string         `json:"menu_code"`
	ModuleCode     *string         `json:"module_code"`
	TargetType     string          `json:"target_type"`
	TargetID       string          `json:"target_id"`
	Account        string          `json:"account"`
	SubjectType    string          `json:"subject_type"`
	LoginType      *int32          `json:"login_type"`
	ClientIP       string          `json:"client_ip"`
	Location       json.RawMessage `json:"location"`
	DeviceType     string          `json:"device_type"`
	UDID           string          `json:"udid"`
	SessionID      string          `json:"session_id"`
}

// detail 提取审计原文中的操作人、目标、登录和分类明细。
func (r row) detail() apiEvent {
	var fields struct{ Audit, Login map[string]json.RawMessage }
	_ = json.Unmarshal(r.Payload, &fields)
	a, l := fields.Audit, fields.Login
	var target map[string]json.RawMessage
	_ = json.Unmarshal(a["target"], &target)
	var loginType *int32
	_ = json.Unmarshal(l["loginType"], &loginType)
	description := auditString(a, "descriptionKey")
	if utf8.RuneCountInString(description) > 255 {
		description = ""
	}
	ip := normalizeIP(auditString(a, "clientIp"))
	if ip == "" {
		ip = normalizeIP(auditString(a, "ip"))
	}
	detail := apiEvent{EventID: r.EventID, OperatorCode: r.SiteCode, OccurredAt: r.OccurredAt, EventType: r.EventType, TraceID: r.TraceID, Outcome: r.Outcome,
		ActorID: auditString(a, "actorId"), ActorAccount: auditString(a, "actorAccount"), ActorType: auditString(a, "actorType"),
		ActionKey: r.ActionKey, DescriptionKey: description, MenuCode: r.MenuCode, ModuleCode: r.ModuleCode,
		TargetType: auditString(target, "type"), TargetID: auditString(target, "id"),
		FailReason: auditString(a, "failReason"),
		Account:    auditString(l, "account"), SubjectType: auditString(l, "subjectType"), LoginType: loginType,
		ClientIP: ip, Location: a["location"], DeviceType: auditString(a, "deviceType"), UDID: auditString(a, "udid"), SessionID: auditString(a, "sessionId")}
	if c := r.Classification; c != nil {
		detail.CatalogID, detail.ActionName, detail.DescriptionKey = &c.ID, &c.ActionName, c.DescriptionKey
	}
	return detail
}

// normalizeIP 转换 IP 为标准表示并过滤非法地址。
func normalizeIP(value string) string {
	addr, err := netip.ParseAddr(value)
	if err != nil || addr.Zone() != "" {
		return ""
	}
	return addr.Unmap().String()
}
