package schema

import (
	"encoding/json"
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"time"
)

// MaintenanceLog 保存一次批量操作的原请求及结果，既用于日志也用于幂等。
type MaintenanceLog struct{ ent.Schema }

// Fields 不保存管理员Token，不把调度受理当成分站执行成功。
func (MaintenanceLog) Fields() []ent.Field {
	return []ent.Field{
		field.JSON("messages", json.RawMessage{}).
			Optional().
			Comment("维护多语言纯文案；当前计划更新，日志和事件保留原快照"),
		field.Int64("id"),
		field.String("request_no").
			NotEmpty().
			MaxLen(64).
			Comment("同管理员同操作重试编号"),
		field.String("request_hash").MinLen(64).
			MaxLen(64).
			Comment("规范化业务请求SHA-256"),
		field.Int64("sender_id").
			Positive().
			Comment("Core核实的总站管理员ID"),
		field.String("action").
			MaxLen(16).
			Comment("apply设置、open开放、kick踢管理员"),
		field.JSON("targets", json.RawMessage{}).
			Comment("本次核实分站ID和编码快照"),
		field.JSON("results", json.RawMessage{}).
			Comment("各分站新版本及投递通知ID"),
		field.Time("created_at").
			Default(time.Now).
			Comment("本次设置提交UTC时间"),
	}
}

// Indexes 同管理员请求编号唯一，支持操作时间倒序分页。
func (MaintenanceLog) Indexes() []ent.Index {
	return []ent.Index{index.Fields("sender_id", "request_no").
		Unique(), index.Fields("created_at", "id")}
}

// Annotations 与计划和投递指令同事务保存。
func (MaintenanceLog) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.WithComments(true), entsql.Annotation{Table: "maintenance_log"}, schema.Comment("分站后台维护操作日志及去重结果")}
}
