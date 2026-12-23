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

// MaintenanceEvent 与状态或踢线同事务保存，agent转发opmess成功后确认。
type MaintenanceEvent struct{ ent.Schema }

// Fields 旧版事件已在Core事务中改Salt，新增列默认已完成；新任务显式写false。
// 本页只保存SHA-256摘要，不保存Salt、密码或Token。
func (MaintenanceEvent) Fields() []ent.Field {
	return []ent.Field{
		field.JSON("messages", json.RawMessage{}).
			Optional().
			Comment("维护多语言纯文案；当前计划更新，日志和事件保留原快照"),
		field.Int64("id"),
		field.Int64("rotation_cursor").
			Default(0).
			Comment("已完成Salt快照分页的最大管理员ID"),
		field.JSON("rotation_users", json.RawMessage{}).
			Optional().
			Comment("当前页管理员会话摘要快照，发送前持久化，不记录日志"),
		field.Bool("rotation_last_page").
			Default(false).
			Comment("当前快照是末页，分段完成后仍保留此标记"),
		field.Bool("rotation_ready").
			Default(false).
			Comment("当前页快照已保存，重试不得重新读取覆盖"),
		field.Bool("logout_completed").
			Default(true).
			Comment("本事件所有管理员Salt已处理，才允许发送退出提醒"),
		field.String("operator_code").
			NotEmpty().
			MaxLen(64).
			Comment("只提醒该分站后台"),
		field.Int64("revision").
			Positive().
			Comment("生成事件时的维护版本"),
		field.String("kind").
			MaxLen(32).
			Comment("maintenance_warning、maintenance_started、maintenance_ended、force_logout"),
		field.Time("starts_at").
			Comment("关联维护开始时间"),
		field.Time("ends_at").
			Comment("关联维护结束时间"),
		field.Time("created_at").
			Default(time.Now).
			Comment("事件产生UTC时间"),
		field.Bool("acknowledged").
			Default(false).
			Comment("opmess接受发布后置true，不代表浏览器收到"),
	}
}

// Indexes 支持有界扫描未转发事件，重复确认不产生新事件。
func (MaintenanceEvent) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("acknowledged", "id"),                // 待转发事件按ID读取。
		index.Fields("operator_code", "revision", "kind"), // 核对本版本开始任务，避免扫描历史事件。
	}
}

// Annotations 事件与登录状态表共库，不跨库事务。
func (MaintenanceEvent) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.WithComments(true), entsql.Annotation{Table: "maintenance_event"}, schema.Comment("分站维护待通知事件")}
}
