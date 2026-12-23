package schema

import (
	"encoding/json"
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"time"
)

// OperatorMaintenance 保存总站对每个分站后台的最新维护设置。
type OperatorMaintenance struct{ ent.Schema }

// Fields 每次设置、开放或单独踢线递增版本，保留上次维护时段供单独踢线使用。
func (OperatorMaintenance) Fields() []ent.Field {
	return []ent.Field{
		field.JSON("messages", json.RawMessage{}).
			Optional().
			Comment("维护多语言纯文案；当前计划更新，日志和事件保留原快照"),
		field.Int64("id"),
		field.Int64("operator_id").
			Positive().
			Unique().
			Comment("资料RPC核实的分站ID"),
		field.String("operator_code").
			NotEmpty().
			MaxLen(64).
			Unique().
			Comment("分站编码快照"),
		field.Int64("revision").
			Default(0).
			Comment("0尚无设置，每次操作递增"),
		field.Time("starts_at").
			Optional().Nillable().
			Comment("当前后台维护开始UTC时间"),
		field.Time("ends_at").
			Optional().Nillable().
			Comment("当前后台维护结束UTC时间"),
		field.Bool("auto_open").
			Default(false).
			Comment("true到结束时间自动开放，false须手动开放，历史计划默认手动"),
		field.Bool("notify_before").
			Default(false).
			Comment("提前两分钟提醒管理员，会员暂不处理"),
		field.Int64("notice_id").
			Default(0).
			Comment("最新维护任务ID；沿用notice_id字段以兼容接口"),
		field.Int64("sender_id").
			Default(0).
			Comment("最新操作的总站管理员ID"),
		field.Time("updated_at").
			Default(time.Now).
			Comment("设置保存时间，不代表分站执行时间"),
	}
}

// Annotations 沿用原Ent迁移新增独立状态表，不改分站资料表。
func (OperatorMaintenance) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.WithComments(true), entsql.Annotation{Table: "operator_maintenance"}, schema.Comment("总站分站后台维护计划")}
}
