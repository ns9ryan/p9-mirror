// Package mongomodel 定义审计摄取和查询共用的 BSON 文档。
package mongomodel

import (
	"encoding/json"
	"time"
)

//go:generate go tool gomongodbgen -add-map=encoding/json.RawMessage,oa.98ent.com/p9/log-center/internal/mongomodel.LocationField,oa.98ent.com/p9/log-center/internal/mongomodel.NewLocationField,true

// Detail 保存审计筛选及展示使用的明细字段。
type Detail struct {
	Realm          string          `bson:"realm"`
	CatalogID      *int64          `bson:"catalog_id"`
	ActionName     *string         `bson:"action_name"`
	FailReason     string          `bson:"fail_reason"`
	EventID        int64           `bson:"event_id"`
	OperatorCode   string          `bson:"operator_code"`
	OccurredAt     time.Time       `bson:"occurred_at"`
	EventType      string          `bson:"event_type"`
	TraceID        string          `bson:"trace_id"`
	Outcome        string          `bson:"outcome"`
	ActorID        string          `bson:"actor_id"`
	ActorAccount   string          `bson:"actor_account"`
	ActorType      string          `bson:"actor_type"`
	ActionKey      *string         `bson:"action_key"`
	DescriptionKey string          `bson:"description_key"`
	MenuCode       *string         `bson:"menu_code"`
	ModuleCode     *string         `bson:"module_code"`
	TargetType     string          `bson:"target_type"`
	TargetID       string          `bson:"target_id"`
	Account        string          `bson:"account"`
	SubjectType    string          `bson:"subject_type"`
	LoginType      *int32          `bson:"login_type"`
	ClientIP       string          `bson:"client_ip"`
	Location       json.RawMessage `bson:"location"`
	DeviceType     string          `bson:"device_type"`
	UDID           string          `bson:"udid"`
	SessionID      string          `bson:"session_id"`
}

//go:generate go tool gomongodbgen -add-map=encoding/json.RawMessage,oa.98ent.com/p9/log-center/internal/mongomodel.LocationField,oa.98ent.com/p9/log-center/internal/mongomodel.NewLocationField,true

// Event 保存原始事件快照和 Doris 补写状态。
type Event struct {
	ID           int64     `bson:"_id"`
	Fingerprint  []byte    `bson:"fingerprint"`
	DorisWritten bool      `bson:"doris_written"`
	IngestedAt   time.Time `bson:"ingested_at"`
	Source       string    `bson:"source"`
	Event        []byte    `bson:"event_json"`
	Detail       Detail    `bson:"detail"`
}
