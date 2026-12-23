package schema

import (
	"time"

	"entgo.io/ent"
	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// MemberNoticeReceiver 保存指定接收会员的待处理任务及个人状态，不复制正文。
type MemberNoticeReceiver struct {
	ent.Schema
}

// Fields 创建时只写待处理关系，阅读和清空时间保持NULL，不代表已送达。
func (MemberNoticeReceiver) Fields() []ent.Field {
	fields := []ent.Field{
		field.Int64("id").
			Comment("会员通知收件关系主键"),
		field.String("operator_code").
			NotEmpty().
			MaxLen(64).
			Immutable().
			Comment("接收会员所属分站"),
		field.Int64("notice_id").
			Positive().
			Immutable().
			Comment("本服务member_notice主键"),
		field.Int64("member_id").
			Positive().
			Immutable().
			Comment("本站CRM核实的会员数据库ID"),
		field.Int64("status").
			Default(0).
			Range(0, 3).
			Comment("MQTT提醒状态：0待发送或重试，1Broker已确认，2停止重试，3过期；不代表会员已读"),
		field.Time("next_attempt_at").
			SchemaType(map[string]string{dialect.Postgres: "timestamptz(3)"}).
			Comment("首次发送或下次重试时间，仅状态0参与扫描；不是会员阅读时间"),
		field.Time("read_at").
			Optional().
			Nillable().
			SchemaType(map[string]string{dialect.Postgres: "timestamptz(3)"}).
			Comment("当前会员首次阅读时间，NULL未读"),
		field.Time("deleted_at").
			Optional().
			Nillable().
			SchemaType(map[string]string{dialect.Postgres: "timestamptz(3)"}).
			Comment("当前会员清空时间，NULL正常展示"),
		field.Time("created_at").
			Default(time.Now).
			Immutable().
			SchemaType(map[string]string{dialect.Postgres: "timestamptz(3)"}).
			Comment("与正文共用的创建时间"),
	}
	return append(fields, memberReceiverSendFields()...)
}

// memberReceiverSendFields 追加提醒重试及任务占用字段，旧记录默认0次、空错误，确认及租约为NULL。
func memberReceiverSendFields() []ent.Field {
	return []ent.Field{
		field.Int("attempt_count").
			Default(0).
			NonNegative().
			Comment("已尝试MQTT发布次数，含首次，Broker离线不增加；进程重启不清零"),
		field.String("last_error").
			Default("").
			MaxLen(1000).
			Comment("提醒最近通用失败原因，默认空；不保存凭据、SQL或通知正文"),
		field.Time("broker_acked_at").
			Optional().
			Nillable().
			SchemaType(map[string]string{dialect.Postgres: "timestamptz(3)"}).
			Comment("服务收到Broker发布确认的时间，NULL未确认；不代表会员收到或已读"),
		field.String("lease_token").
			Optional().
			Nillable().
			NotEmpty().
			MaxLen(64).
			Comment("当前任务领取标识，未领取为NULL；结果更新须与该标识匹配"),
		field.Time("lease_until").
			Optional().
			Nillable().
			SchemaType(map[string]string{dialect.Postgres: "timestamptz(3)"}).
			Comment("领取到期时间，NULL未领取；进程中断后允许其他实例重新领取"),
	}
}

// Indexes 保证同分站同通知同会员唯一，并支持后台到期和个人收件查询。
func (MemberNoticeReceiver) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("operator_code", "notice_id", "member_id").
			Unique().
			StorageKey("uk_member_notice_receiver"),
		index.Fields("status", "next_attempt_at", "id").
			StorageKey("idx_member_notice_receiver_due"),
		index.Fields("operator_code", "member_id", "created_at", "id").
			StorageKey("idx_member_notice_inbox"),
	}
}

// Annotations 只创建本服务收件关系表，不向CRM会员表写入或建立跨服务外键。
func (MemberNoticeReceiver) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.WithComments(true),
		schema.Comment("会员通知收件关系及个人状态"),
		entsql.Annotation{
			Table: "member_notice_receiver", // 一名指定会员一条关系，正文存主表。
			Checks: map[string]string{
				"ck_member_notice_receiver_ids":     "notice_id > 0 AND member_id > 0",
				"ck_member_notice_receiver_status":  "status BETWEEN 0 AND 3",
				"ck_member_notice_receiver_attempt": "attempt_count >= 0",                            // 历史记录由默认值0满足。
				"ck_member_notice_receiver_lease":   "(lease_token IS NULL) = (lease_until IS NULL)", // 租约成对保存。
			},
		},
	}
}
