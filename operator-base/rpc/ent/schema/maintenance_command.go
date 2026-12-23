package schema

import (
	"encoding/json"
	"time"

	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
)

// MaintenanceCommand 保存每次下发的去重结果，不因维护结束删除。
type MaintenanceCommand struct{ ent.Schema }

// Fields 同投递编号必须保持相同请求摘要，重试返回首次结果。
func (MaintenanceCommand) Fields() []ent.Field {
	return []ent.Field{
		field.Int64("id"),
		field.String("delivery_no").
			NotEmpty().
			MaxLen(64).
			Unique().
			Comment("agent收到的原投递编号"),
		field.String("request_hash").MinLen(64).
			MaxLen(64).
			Comment("规范化指令SHA-256"),
		field.String("operator_code").
			NotEmpty().
			MaxLen(64).
			Comment("目标分站，不接受跨站重试"),
		field.JSON("result", json.RawMessage{}).
			Comment("首次保存回执JSON，包含旧版本是否忽略"),
		field.Time("created_at").
			Default(time.Now).
			Comment("首次事务提交使用的UTC时间"),
	}
}

// Annotations 新增去重记录，不修改原认证表。
func (MaintenanceCommand) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.WithComments(true), entsql.Annotation{Table: "maintenance_command"}, schema.Comment("分站维护指令去重记录")}
}
