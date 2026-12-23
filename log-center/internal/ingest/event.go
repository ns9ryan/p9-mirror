// 本文件负责摄取事件模型和消息载荷校验。
package ingest

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"oa.98ent.com/p9/log-center/internal/catalog"

	oteltrace "go.opentelemetry.io/otel/trace"
)

type row struct {
	Classification *catalog.Classification `json:"classification,omitempty"`
	CatalogID      int64                   `json:"-"`
	CatalogAction  string                  `json:"-"`
	DescriptionKey string                  `json:"-"`
	EventID        int64                   `json:"event_id"`
	SiteCode       string                  `json:"operator_code"`
	MenuCode       *string                 `json:"menu_code"`
	ModuleCode     *string                 `json:"module_code"`
	ActionKey      *string                 `json:"action_key"`
	EventType      string                  `json:"event_type"`
	Source         string                  `json:"source"`
	TraceID        string                  `json:"trace_id"`
	Outcome        string                  `json:"outcome"`
	OccurredAt     time.Time               `json:"occurred_at"`
	Payload        json.RawMessage         `json:"payload"`
	BeforeSnapshot json.RawMessage         `json:"before_snapshot"`
	AfterSnapshot  json.RawMessage         `json:"after_snapshot"`
}

// decode 解析事件载荷并校验事件 ID 与消息键。
func decode(key, value []byte) (row, bool, error) {

	if !utf8.Valid(value) {
		return row{}, false, errors.New("invalid event UTF-8")
	}
	var discriminator struct {
		EventType string `json:"eventType"`
	}
	if err := json.Unmarshal(value, &discriminator); err != nil || discriminator.EventType == "" {
		return row{}, false, errors.New("missing eventType or invalid event JSON")
	}
	if discriminator.EventType != "OPERATION" && discriminator.EventType != "LOGIN" &&
		discriminator.EventType != "BEHAVIOR" {
		return row{}, false, nil
	}
	var payload struct {
		Version              int                     `json:"version"`
		CatalogID            int64                   `json:"catalogId"`
		CatalogAction        string                  `json:"actionKey"`
		DescriptionKey       string                  `json:"descriptionKey"`
		Classification       *catalog.Classification `json:"classification"`
		EventID              int64                   `json:"eventId,string"`
		SiteCode             json.RawMessage         `json:"siteCode"`
		Source               string                  `json:"source"`
		TraceID              string                  `json:"traceId"`
		Outcome              string                  `json:"outcome"`
		OccurredAtUnixMS     int64                   `json:"occurredAtUnixMs"`
		Fields               json.RawMessage         `json:"fields"`
		BeforeSnapshot       json.RawMessage         `json:"before_snapshot"`
		AfterSnapshot        json.RawMessage         `json:"after_snapshot"`
		LegacyBeforeSnapshot json.RawMessage         `json:"beforeData"`
		LegacyAfterSnapshot  json.RawMessage         `json:"afterData"`
	}
	if err := json.Unmarshal(value, &payload); err != nil {
		return row{}, false, errors.New("invalid audit event fields")
	}
	if payload.Version != 0 && payload.Version != 2 ||
		payload.Version == 2 && (payload.Classification != nil || payload.CatalogID < 0 ||
			(payload.CatalogAction != "" && !catalogIdentifier.MatchString(payload.CatalogAction)) ||
			payload.CatalogID == 0 && payload.CatalogAction == "" && payload.DescriptionKey != "") ||
		payload.Version == 0 && (payload.CatalogID != 0 || payload.CatalogAction != "") {
		return row{}, false, errors.New("invalid envelope version or catalog reference")
	}
	// 优先读取新版快照字段，缺省时兼容留在 Kafka 中的旧消息。
	if len(payload.BeforeSnapshot) == 0 {
		payload.BeforeSnapshot = payload.LegacyBeforeSnapshot
	}
	if len(payload.AfterSnapshot) == 0 {
		payload.AfterSnapshot = payload.LegacyAfterSnapshot
	}

	var siteCode string
	if len(payload.SiteCode) != 0 {
		if err := json.Unmarshal(payload.SiteCode, &siteCode); err != nil || len(siteCode) > 128 {
			return row{}, false, errors.New("invalid siteCode")
		}
	}
	var fields struct {
		Audit map[string]json.RawMessage `json:"audit"`
	}
	// 历史事件的 fields 可能没有 audit 对象，分类列允许为空。
	_ = json.Unmarshal(payload.Fields, &fields)
	if payload.EventID <= 0 || string(key) != strconv.FormatInt(payload.EventID, 10) {
		return row{}, false, errors.New("invalid eventId or mismatched Kafka key")
	}
	traceID, err := oteltrace.TraceIDFromHex(payload.TraceID)
	if err != nil || len(payload.Source) == 0 || len(payload.Source) > 128 || strings.ContainsRune(payload.Source, 0) {
		return row{}, false, errors.New("invalid traceId or source")
	}
	switch payload.Outcome {
	case "SUCCESS", "FAILED", "UNKNOWN":
	default:
		return row{}, false, errors.New("invalid outcome")
	}
	occurredAt := time.UnixMilli(payload.OccurredAtUnixMS).UTC()
	if payload.OccurredAtUnixMS <= 0 || occurredAt.Year() > 9999 {
		return row{}, false, errors.New("invalid occurredAtUnixMs")
	}
	r := row{
		Classification: payload.Classification, CatalogID: payload.CatalogID, CatalogAction: payload.CatalogAction, DescriptionKey: payload.DescriptionKey,
		EventID: payload.EventID, EventType: discriminator.EventType, SiteCode: siteCode,
		MenuCode: auditCode(fields.Audit["menuCode"]), ModuleCode: auditCode(fields.Audit["moduleCode"]),
		ActionKey: auditCode(fields.Audit["actionKey"]),
		Source:    payload.Source, TraceID: traceID.String(), Outcome: payload.Outcome,
		OccurredAt: occurredAt, Payload: payload.Fields, BeforeSnapshot: payload.BeforeSnapshot,
		AfterSnapshot: payload.AfterSnapshot,
	}
	if c := r.Classification; c != nil {
		if c.ID <= 0 || c.ActionKey == "" || c.ActionName == "" {
			return row{}, false, errors.New("invalid catalog classification")
		}
		r.MenuCode, r.ModuleCode, r.ActionKey = optionalCode(c.MenuCode), optionalCode(c.ModuleCode), &c.ActionKey
	}
	return r, true, nil
}

// optionalCode 把非空编码转换为可选字符串字段。
func optionalCode(code string) *string {
	if code == "" {
		return nil
	}
	return &code
}

// auditCode 读取审计载荷中的可选分类编码。
func auditCode(raw json.RawMessage) *string {
	var value string
	if json.Unmarshal(raw, &value) != nil || value == "" || len(value) > 128 {
		return nil
	}
	return &value
}
