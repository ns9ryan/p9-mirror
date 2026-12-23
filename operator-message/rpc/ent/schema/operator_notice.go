package schema

import (
	"encoding/json"
	"time"

	"entgo.io/ent"
	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// OperatorNotice 保存分站收到的总站通知，不混用总站主表或Agent调度任务表。
type OperatorNotice struct {
	ent.Schema
}

// Fields 定义通知身份和内容；首次保存后保留原值，重复接收不更新文字或接收时间。
func (OperatorNotice) Fields() []ent.Field {
	fields := []ent.Field{
		field.Int64("id").
			Comment("分站通知本地主键"),
		field.String("operator_code").
			NotEmpty().
			MaxLen(64).
			Immutable().
			Comment("认证允许的目标分站编码"),
		field.Int64("operator_id").
			Positive().
			Immutable().
			Comment("分站在总站的ID，不是本地外键"),
		field.Int64("message_id").
			Positive().
			Immutable().
			Comment("总站通知ID，不是本地外键"),
		field.String("delivery_no").
			NotEmpty().
			MaxLen(64).
			Immutable().
			Comment("原投递编号，同分站唯一，重试不变"),
		field.String("content_hash").
			MinLen(64).
			MaxLen(64).
			Immutable().
			Comment("规范化通知内容SHA-256摘要，不含提交时间"),
		field.Enum("type").
			Values("official").
			Immutable().
			Comment("通知类型，当前只支持official官方通知"),
		field.JSON("titles", json.RawMessage{}).
			Immutable().
			SchemaType(map[string]string{dialect.Postgres: "jsonb"}).
			Comment("多语言标题数组，language_code和text"),
		field.JSON("contents", json.RawMessage{}).
			Immutable().
			SchemaType(map[string]string{dialect.Postgres: "jsonb"}).
			Comment("多语言正文数组，与标题语言对应"),
	}
	return append(fields, operatorNoticeTimeFields()...)
}

// operatorNoticeTimeFields 定义来源和时间；已读状态按账号另行维护，不将分站接收当成用户已读。
func operatorNoticeTimeFields() []ent.Field {
	return []ent.Field{
		field.Int64("sender_id").
			Positive().
			Immutable().
			Comment("原总站创建管理员ID"),
		field.Time("sent_at").
			Immutable().
			SchemaType(map[string]string{dialect.Postgres: "timestamptz(3)"}).
			Comment("首次成功接收对应的提交时间"),
		field.Time("expires_at").
			Optional().
			Nillable().
			Immutable().
			SchemaType(map[string]string{dialect.Postgres: "timestamptz(3)"}).
			Comment("有效期，NULL永久有效，过期不展示但保留历史"),
		field.Time("received_at").
			Default(time.Now).
			Immutable().
			SchemaType(map[string]string{dialect.Postgres: "timestamptz(3)"}).
			Comment("首次保存成功时间，重复接收不改变"),
	}
}

// Indexes 使用分站加投递编号去重，查询列表按分站和首次接收时间分页。
func (OperatorNotice) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("operator_code", "delivery_no").
			Unique().
			StorageKey("uk_operator_notice_delivery"),
		index.Fields("operator_code", "received_at", "id").
			StorageKey("idx_operator_notice_received"),
	}
}

// Annotations 只定义本服务新表，不修改分站其他业务表。
func (OperatorNotice) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.WithComments(true),
		schema.Comment("分站收到的总站通知"),
		entsql.Annotation{
			Table: "operator_notice", // 独立通知表，不关联原Agent节点。
			Checks: map[string]string{
				"ck_operator_notice_ids":  "message_id > 0 AND operator_id > 0 AND sender_id > 0", // 来源ID须有效。
				"ck_operator_notice_type": "type = 'official'",                                    // 当前不接维护执行。
			},
		},
	}
}
