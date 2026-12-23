package schema

import (
	"encoding/json"
	"time"

	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
)

// OperatorMaintenance 保存本站后台的当前维护版本，不涉及会员及H5。
type OperatorMaintenance struct{ ent.Schema }

// Fields 计划先持久化；到点开始，按计划手动或到期开放。
func (OperatorMaintenance) Fields() []ent.Field {
	return []ent.Field{
		field.JSON("messages", json.RawMessage{}).
			Optional().
			Comment("维护多语言纯文案；当前计划更新，日志和事件保留原快照"),
		field.Int64("id"),
		field.String("operator_code").
			NotEmpty().
			MaxLen(64).
			Unique().
			Comment("本站base管理的分站编码"),
		field.Int64("revision").
			Default(0).
			NonNegative().
			Comment("总站递增维护版本，0为事务内新建占位，旧版本不可覆盖"),
		field.String("action").
			MaxLen(16).
			Comment("apply设置、open开放、kick单独踢线"),
		field.Time("starts_at").
			Default(time.Now).
			Comment("计划开始UTC时间"),
		field.Time("ends_at").
			Default(time.Now).
			Comment("计划结束UTC时间，仅自动模式到期恢复开放"),
		field.Bool("is_active").
			Default(false).
			Comment("后台维护开关，开始置true，手动或自动开放置false"),
		field.Bool("auto_open").
			Default(false).
			Comment("true到结束时间自动开放，false须手动开放，历史计划默认手动"),
		field.Bool("notify_before").
			Default(false).
			Comment("提前120秒提醒分站管理员，与会员踢线无关"),
		field.Bool("started").
			Default(false).
			Comment("本版本开始踢线已处理完成"),
		field.Bool("notified").
			Default(false).
			Comment("本版本提前提醒事件已写入待通知表"),
		field.Bool("ended").
			Default(false).
			Comment("本版本已开放并保存结束事件，不表示浏览器已收到"),
		field.Int64("sender_id").
			Positive().
			Comment("总站设置管理员ID"),
		field.Time("updated_at").
			Default(time.Now).
			Comment("本分站维护版本保存UTC时间"),
	}
}

// Annotations 分站执行状态使用原表名，总站base保存独立计划。
func (OperatorMaintenance) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.WithComments(true),
		entsql.Annotation{Table: "sys_operator_maintenance"}, // 分站base保存执行状态，总站base另表保存计划。
		schema.Comment("分站后台维护状态"),
	}
}
