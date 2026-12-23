package schema

import (
	"encoding/json"
	"time"

	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// MaintenanceDelivery 总站维护专用待下发任务，不进入通知投递表。
type MaintenanceDelivery struct{ ent.Schema }

// Fields 业务编号、重试时间和租约持久化，WS断线或进程退出后可恢复。
func (MaintenanceDelivery) Fields() []ent.Field {
	return []ent.Field{
		field.Int64("id"),
		field.String("delivery_no").
			Unique().
			MaxLen(64).
			Comment("稳定业务编号，agent保存按此去重"),
		field.Int64("operator_id").
			Positive().
			Comment("分站资料ID"),
		field.String("operator_code").
			NotEmpty().
			MaxLen(64).
			Comment("目标分站编码，di按现有节点关系定位"),
		field.Int64("sender_id").
			Positive().
			Comment("总站操作人ID"),
		field.JSON("payload", json.RawMessage{}).
			Comment("首次保存的维护指令快照，重试不改"),
		field.Int64("status").
			Default(0).
			Comment("0待发、1待结果、2重试、3分站已保存、4失败"),
		field.Int64("attempt_count").
			Default(0).
			Comment("调度执行批次，失败后下批仍沿用业务编号"),
		field.String("task_no").
			Default("").
			Comment("di原任务编号"),
		field.Time("next_attempt_at").
			Default(time.Now).
			Comment("下次提交或核对时间"),
		field.String("lease_token").
			Default("").
			Comment("当前实例领取标识"),
		field.Time("lease_until").
			Optional().Nillable().
			Comment("进程退出后等待此时间再接管"),
		field.String("last_error").
			Default("").
			MaxLen(255).
			Comment("不含敏感信息的失败原因"),
		field.Time("received_at").
			Optional().Nillable().
			Comment("分站base首次保存时间，不代表到点踢线"),
		field.Time("created_at").
			Default(time.Now).
			Comment("任务首次保存时间"),
	}
}

// Annotations 只由总站分站管理服务迁移和读写，不关联通知表。
func (MaintenanceDelivery) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "operator_maintenance_delivery"}, schema.Comment("总站维护指令投递任务")}
}

// Indexes 支持按状态及到期时间领取，不扫描全部历史投递。
func (MaintenanceDelivery) Indexes() []ent.Index {
	return []ent.Index{index.Fields("status", "next_attempt_at")}
}
