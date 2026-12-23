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

// MemberNotice 保存管理员手动和业务事件生成的会员通知，与总站官方通知分开。
type MemberNotice struct {
	ent.Schema
}

// Fields 定义创建内容与去重身份，所有业务内容在首次创建后保留原值。
func (MemberNotice) Fields() []ent.Field {
	fields := []ent.Field{
		field.Int64("id").
			Comment("会员通知主键"),
		field.String("operator_code").
			NotEmpty().
			MaxLen(64).
			Immutable().
			Comment("接收会员所属分站"),
		field.Int64("sender_id").
			NonNegative().
			Immutable().
			Comment("本站Core验证的发送管理员ID，自动业务通知为0"),
		field.String("request_no").
			NotEmpty().
			MaxLen(64).
			Immutable().
			Comment("手动为原请求编号，自动为来源及事件编号的SHA-256"),
		field.String("request_hash").
			MinLen(64).
			MaxLen(64).
			Immutable().
			Comment("规范化创建请求的SHA-256"),
		field.Int("receiver_count").
			Range(1, 1000).
			Immutable().
			Comment("原接收会员总数，重试不改变"),
		field.JSON("titles", json.RawMessage{}).
			Immutable().
			Comment("多语言标题，language_code和text"),
		field.JSON("contents", json.RawMessage{}).
			Immutable().
			Comment("多语言正文，与标题语言对应"),
		field.Time("scheduled_at").
			Optional().
			Nillable().
			Immutable().
			SchemaType(map[string]string{dialect.Postgres: "timestamptz(3)"}).
			Comment("计划处理时间，NULL表示立即"),
		field.Time("expires_at").
			Optional().
			Nillable().
			Immutable().
			SchemaType(map[string]string{dialect.Postgres: "timestamptz(3)"}).
			Comment("过期时间，NULL不过期"),
		field.Time("created_at").
			Default(time.Now).
			Immutable().
			SchemaType(map[string]string{dialect.Postgres: "timestamptz(3)"}).
			Comment("创建提交时使用的毫秒时间"),
		field.Time("deleted_at").
			Optional().
			Nillable().
			SchemaType(map[string]string{dialect.Postgres: "timestamptz(3)"}).
			Comment("管理员软删除时间，NULL正常展示；删除后停止待发送提醒，保留正文及去重记录"),
		field.Int64("deleted_by").
			Default(0).
			NonNegative().
			Comment("首次软删除的本站管理员ID，历史及未删除通知为0"),
	}
	return append(fields, memberNoticeEventFields()...) // 追加事件来源字段，旧字段及手动语义保持原样。
}

// memberNoticeEventFields 为旧记录补空来源及NULL事件编号，允许原手动记录满足新增约束。
func memberNoticeEventFields() []ent.Field {
	return []ent.Field{
		field.String("source_code").
			Default("").
			MaxLen(64).
			Immutable().
			Comment("业务认证来源，历史及手动通知为空字符串"),
		field.String("event_no").
			Optional().
			Nillable().
			NotEmpty().
			MaxLen(64).
			Immutable().
			Comment("同来源同分站的事件去重编号，手动及历史通知为NULL"),
		field.String("event_type").
			Default("").
			MaxLen(64).
			Immutable().
			Comment("自动通知模板编码，历史及手动通知为空字符串"),
	}
}

// Indexes 保留手动请求约束；自动事件按分站、来源及编号唯一，NULL不限制历史手动记录。
func (MemberNotice) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("operator_code", "sender_id", "request_no").
			Unique().
			StorageKey("uk_member_notice_request"),
		index.Fields("operator_code", "created_at", "id").
			StorageKey("idx_member_notice_created"),
		index.Fields("operator_code", "source_code", "event_no").
			Unique().
			StorageKey("uk_member_notice_event"),
	}
}

// Annotations 由原Ent入口创建独立新表，不改变原管理员通知表。
func (MemberNotice) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.WithComments(true),
		schema.Comment("分站手动及自动会员通知正文"),
		entsql.Annotation{
			Table: "member_notice", // 正文只保存一份，不按接收人重复保存。
			Checks: map[string]string{
				"ck_member_notice_sender_v2": "sender_id >= 0 AND receiver_count BETWEEN 1 AND 1000", // 换名使原迁移替换旧约束。
				"ck_member_notice_source": "(sender_id > 0 AND source_code = '' AND event_no IS NULL AND event_type = '') OR " +
					"(sender_id = 0 AND source_code <> '' AND event_no IS NOT NULL AND event_type <> '')",
				"ck_member_notice_hash":   "request_hash ~ '^[0-9a-f]{64}$'",
				"ck_member_notice_expiry": "expires_at IS NULL OR expires_at > COALESCE(scheduled_at, created_at)",
			},
		},
	}
}
