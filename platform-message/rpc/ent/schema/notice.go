package schema

import (
	"encoding/json"

	"oa.98ent.com/p9/platform-message/pkg/notice"
	"oa.98ent.com/p9/platform-message/rpc/ent/schema/mixins"

	"entgo.io/ent"
	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// Notice 保存总站通知内容，一条通知可以发给多个分站。
type Notice struct {
	ent.Schema
}

// Fields 定义创建请求、通知内容和发送设置，通知创建后不修改这些字段。
func (Notice) Fields() []ent.Field {
	fields := []ent.Field{
		field.String("request_no").
			NotEmpty().
			MaxLen(64).
			Immutable().
			Comment("创建请求编号，同一管理员重试时使用原编号"),

		field.String("request_hash").
			MinLen(64).
			MaxLen(64).
			Immutable().
			Comment("请求内容的 SHA-256 小写十六进制摘要，用于核对重复请求内容"),

		field.Enum("type").
			Values(string(notice.TypeOfficial), string(notice.TypeMaintenance)).
			Immutable().
			SchemaType(map[string]string{
				dialect.Postgres: "varchar(32)", // 与通知类型的字符串值对应。
			}).
			Comment("通知类型：official 官方通知，maintenance 维护通知"),

		field.JSON("titles", json.RawMessage{}).
			Immutable().
			SchemaType(map[string]string{
				dialect.Postgres: "jsonb", // 保存 LocalizedText 数组。
			}).
			Comment("多语言标题，数组元素包含 language_code 和 text"),

		field.JSON("contents", json.RawMessage{}).
			Immutable().
			SchemaType(map[string]string{
				dialect.Postgres: "jsonb", // 保存 LocalizedText 数组。
			}).
			Comment("多语言正文，语言需与标题一一对应，由业务层校验"),

		field.Bool("is_all").
			Default(false).
			Immutable().
			Comment("是否选择全部分站，实际接收分站以投递记录为准"),

		field.Int64("sender_id").
			Positive().
			Immutable().
			Comment("创建通知的总站管理员 ID，取自登录身份"),
	}
	return append(fields, noticeScheduleFields()...)
}

// noticeScheduleFields 定义通知发送时间、有效期及关联维护信息。
func noticeScheduleFields() []ent.Field {
	return []ent.Field{
		field.Time("scheduled_at").
			Optional().
			Nillable().
			Immutable().
			SchemaType(map[string]string{
				dialect.Postgres: "timestamptz(3)", // 接口毫秒时间戳转换为时间点后保存。
			}).
			Comment("计划发送时间，NULL 表示立即发送，对应请求中的 0"),

		field.Time("expires_at").
			Optional().
			Nillable().
			Immutable().
			SchemaType(map[string]string{
				dialect.Postgres: "timestamptz(3)", // 接口毫秒时间戳转换为时间点后保存。
			}).
			Comment("有效期截止时间，NULL 表示永久有效，对应请求中的 0"),

		field.JSON("maintenance_info", json.RawMessage{}).
			Optional().
			Immutable().
			SchemaType(map[string]string{
				dialect.Postgres: "jsonb", // 保存 MaintenanceInfo，不保存维护执行结果。
			}).
			Comment("通知关联的维护信息，普通通知为 NULL，维护通知必须填写"),
	}
}

// Edges 关联本通知的各分站投递记录。
func (Notice) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("deliveries", NoticeDelivery.Type),
	}
}

// Indexes 定义创建去重和通知列表分页索引。
func (Notice) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("sender_id", "request_no").
			Unique().
			StorageKey("uk_notice_sender_request"),
		index.Fields("created_at", "id").
			StorageKey("idx_notice_created_id"),
	}
}

// Mixin 复用主键、创建时间和更新时间。
func (Notice) Mixin() []ent.Mixin {
	return []ent.Mixin{
		mixins.IDMixin{},
		mixins.TimeMixin{},
	}
}

// Annotations 定义表名、中文注释及通知内容和时间约束。
func (Notice) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.WithComments(true),
		schema.Comment("总站通知内容表"),
		entsql.Annotation{
			Table: "notice", // 与各分站投递记录分开保存通知内容。
			Checks: map[string]string{
				"ck_notice_sender":       "sender_id > 0",                       // 管理员 ID 必须有效。
				"ck_notice_request_hash": "request_hash ~ '^[0-9a-f]{64}$'",     // 固定 SHA-256 格式。
				"ck_notice_type":         "type IN ('official', 'maintenance')", // 限定通知类型。
				"ck_notice_titles": "CASE WHEN jsonb_typeof(titles) = 'array' " +
					"THEN jsonb_array_length(titles) > 0 ELSE false END", // 至少提供一种语言的标题。
				"ck_notice_contents": "CASE WHEN jsonb_typeof(contents) = 'array' " +
					"THEN jsonb_array_length(contents) > 0 ELSE false END", // 至少提供一种语言的正文。
				"ck_notice_expiry": "expires_at IS NULL OR expires_at > COALESCE(scheduled_at, created_at)",
				"ck_notice_maintenance": "(type = 'official' AND maintenance_info IS NULL) OR " +
					"(type = 'maintenance' AND maintenance_info IS NOT NULL " +
					"AND jsonb_typeof(maintenance_info) = 'object')", // 维护通知必须关联维护信息。
			},
		},
	}
}
