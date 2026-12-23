package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// NoticeRead 保存管理员个人阅读和清空状态，查询通知不会插入记录。
type NoticeRead struct {
	ent.Schema
}

// Fields 阅读身份与通知归属由RPC核对；不预建每个管理员的收件记录。
func (NoticeRead) Fields() []ent.Field {
	return []ent.Field{
		field.Int64("id").
			Comment("阅读记录本地主键"),
		field.String("operator_code").
			NotEmpty().
			MaxLen(64).
			Immutable().
			Comment("登录管理员所属分站"),
		field.Int64("user_id").
			Positive().
			Immutable().
			Comment("分站Core已认证的管理员ID"),
		field.Int64("notice_id").
			Positive().
			Immutable().
			Comment("本服务通知ID，不关联其他业务表"),
		field.Time("read_at").
			Optional().
			Nillable().
			Immutable().
			SchemaType(map[string]string{dialect.Postgres: "timestamptz(3)"}).
			Comment("首次标记已读时间，NULL表示未读；清空不补写阅读时间"),
		field.Time("deleted_at").
			Optional().
			Nillable().
			SchemaType(map[string]string{dialect.Postgres: "timestamptz(3)"}).
			Comment("当前管理员清空时间，NULL正常展示；不删除通知正文"),
	}
}

// Indexes 同一分站管理员对同一通知共用一条阅读和清空状态。
func (NoticeRead) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("operator_code", "user_id", "notice_id").
			Unique().
			StorageKey("uk_operator_notice_read"),
	}
}

// Annotations 沿用原Ent入口维护阅读表及数据库注释，不改变通知或个人状态数据。
func (NoticeRead) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.WithComments(true),
		schema.Comment("分站管理员通知阅读和清空状态表"),
		entsql.Annotation{
			Table: "operator_notice_read", // 沿用管理员阅读表，追加个人清空状态。
			Checks: map[string]string{
				"ck_operator_notice_read_ids": "user_id > 0 AND notice_id > 0", // 阅读双方标识须有效。
			},
		},
	}
}
