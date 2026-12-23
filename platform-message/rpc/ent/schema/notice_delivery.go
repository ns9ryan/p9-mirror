package schema

import (
	"time"

	"oa.98ent.com/p9/platform-message/rpc/ent/schema/mixins"

	"entgo.io/ent"
	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// NoticeDelivery 保存一条通知发给一个分站的投递记录，不保存管理员已读状态。
type NoticeDelivery struct {
	ent.Schema
}

// Fields 定义接收分站、发送状态和重试时间，分站 ID 不建立跨服务数据库关联。
func (NoticeDelivery) Fields() []ent.Field {
	fields := []ent.Field{
		field.Int64("notice_id").
			Positive().
			Immutable().
			Comment("所属通知 ID，关联本服务 notice 表"),

		field.String("delivery_no").
			NotEmpty().
			MaxLen(64).
			Immutable().
			Comment("投递编号，重试时不变，分站按此编号避免重复保存"),

		field.Int64("operator_id").
			Positive().
			Immutable().
			Comment("接收分站在总站的 ID，创建任务时校验分站及操作权限"),

		field.String("operator_code").
			NotEmpty().
			MaxLen(64).
			Immutable().
			Comment("接收分站编码，发送和接收回执时核对连接所属分站"),

		field.Int64("status").
			Default(0).
			Range(0, 5).
			SchemaType(map[string]string{
				dialect.Postgres: "smallint", // 六种投递状态使用小整数保存。
			}).
			Comment("投递状态：0 待发送，1 等待回执，2 等待重试，3 已保存，4 发送失败，5 已过期"),

		field.Int("attempt_count").
			Default(0).
			NonNegative().
			SchemaType(map[string]string{
				dialect.Postgres: "integer", // 首次发送也计入尝试次数。
			}).
			Comment("已尝试发送次数，0 表示尚未尝试发送"),

		field.Time("next_attempt_at").
			Default(time.Now).
			Optional().
			Nillable().
			SchemaType(map[string]string{
				dialect.Postgres: "timestamptz(3)", // 定时通知创建时须填写计划发送时间。
			}).
			Comment("首次发送或下次重试时间，默认当前时间；不再发送时可清空"),

		field.Time("last_sent_at").
			Optional().
			Nillable().
			SchemaType(map[string]string{
				dialect.Postgres: "timestamptz(3)", // 只在实际发送时填写。
			}).
			Comment("最近一次实际发送时间，尚未发送时为 NULL"),

		field.Time("ack_deadline_at").
			Optional().
			Nillable().
			SchemaType(map[string]string{
				dialect.Postgres: "timestamptz(3)", // 超时后由发送程序安排重试。
			}).
			Comment("本次等待回执的截止时间，不等待回执时可清空"),
	}
	return append(fields, noticeDeliveryResultFields()...)
}

// noticeDeliveryResultFields 定义成功回执、最近错误和任务占用信息。
func noticeDeliveryResultFields() []ent.Field {
	return []ent.Field{
		field.Time("received_at").
			Optional().
			Nillable().
			SchemaType(map[string]string{
				dialect.Postgres: "timestamptz(3)", // 取自通过身份及投递记录核验的成功回执。
			}).
			Comment("分站返回的首次保存成功时间，尚未确认成功时为 NULL"),

		field.Time("confirmed_at").
			Optional().
			Nillable().
			SchemaType(map[string]string{
				dialect.Postgres: "timestamptz(3)", // 使用总站处理回执时的时间。
			}).
			Comment("总站首次收到并核验成功回执的时间，尚未确认成功时为 NULL"),

		field.String("last_error").
			Default("").
			MaxLen(1000).
			Comment("最近一次失败原因，默认空字符串；不得保存密码或密钥"),

		field.String("lease_token").
			NotEmpty().
			MaxLen(64).
			Optional().
			Nillable().
			Comment("本次领取任务的标识，更新处理结果时核对，未占用时为 NULL"),

		field.Time("lease_until").
			Optional().
			Nillable().
			SchemaType(map[string]string{
				dialect.Postgres: "timestamptz(3)", // 占用超时后允许其他实例重新领取。
			}).
			Comment("任务占用截止时间，未占用时与 lease_token 一起清空"),
	}
}

// Edges 关联所属通知；不允许投递记录脱离通知单独存在。
func (NoticeDelivery) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("notice", Notice.Type).
			Ref("deliveries").
			Field("notice_id").
			Unique().
			Required().
			Immutable(),
	}
}

// Indexes 定义投递去重、待发送扫描、回执超时及分站通知列表索引。
func (NoticeDelivery) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("delivery_no").
			Unique().
			StorageKey("uk_notice_delivery_no"),
		index.Fields("notice_id", "operator_id").
			Unique().
			StorageKey("uk_notice_delivery_operator"),
		index.Fields("status", "next_attempt_at", "id").
			StorageKey("idx_notice_delivery_due"),
		index.Fields("status", "ack_deadline_at", "id").
			StorageKey("idx_notice_delivery_ack"),
		index.Fields("operator_id", "created_at", "id").
			StorageKey("idx_notice_delivery_operator_created"),
	}
}

// Mixin 复用主键、创建时间和更新时间。
func (NoticeDelivery) Mixin() []ent.Mixin {
	return []ent.Mixin{
		mixins.IDMixin{},
		mixins.TimeMixin{},
	}
}

// Annotations 定义表名、中文注释及投递状态约束。
func (NoticeDelivery) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.WithComments(true),
		schema.Comment("总站通知分站投递记录表"),
		entsql.Annotation{
			Table: "notice_delivery", // 一条通知对一个分站只保留一条记录。
			Checks: map[string]string{
				"ck_notice_delivery_ids":     "notice_id > 0 AND operator_id > 0",                   // 关联 ID 必须有效。
				"ck_notice_delivery_status":  "status BETWEEN 0 AND 5",                              // 限定六种投递状态。
				"ck_notice_delivery_attempt": "attempt_count >= 0",                                  // 尝试次数不能为负数。
				"ck_notice_delivery_due":     "status NOT IN (0, 2) OR next_attempt_at IS NOT NULL", // 待发送需有时间。
				"ck_notice_delivery_ack":     "status <> 1 OR ack_deadline_at IS NOT NULL",          // 等待回执需有超时时间。
				"ck_notice_delivery_received": "status <> 3 OR " +
					"(received_at IS NOT NULL AND confirmed_at IS NOT NULL)", // 成功需记录两端确认时间。
				"ck_notice_delivery_lease": "(lease_token IS NULL) = (lease_until IS NULL)", // 占用标识与时间成对保存。
			},
		},
	}
}
