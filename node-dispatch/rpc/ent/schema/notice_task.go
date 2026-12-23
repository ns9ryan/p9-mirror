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

	"oa.98ent.com/p9/node-dispatch/rpc/ent/schema/mixins"
)

// NoticeTask 独立保存通知分发任务，不关联 Agent 节点，不触发运维回调。
type NoticeTask struct {
	ent.Schema
}

// Fields 定义通知快照及投递进度；写入 WS 不等于分站已保存。
func (NoticeTask) Fields() []ent.Field {
	fields := []ent.Field{
		field.String("task_no").
			NotEmpty().
			MaxLen(64).
			Unique().
			Immutable().
			Comment("调度生成的通知任务编号"),
		field.String("delivery_no").
			NotEmpty().
			MaxLen(64).
			Unique().
			Immutable().
			Comment("总站投递编号，重试使用同一编号去重"),
		field.Int64("message_id").
			Positive().
			Immutable().
			Comment("总站通知 ID，不是本地外键"),
		field.String("operator_code").
			NotEmpty().
			MaxLen(64).
			Immutable().
			Comment("目标分站编码，按此定位通知专用连接"),
		field.JSON("payload", json.RawMessage{}).
			Immutable().
			SchemaType(map[string]string{dialect.Postgres: "jsonb"}).
			Comment("首次提交的通知正文快照，重试不覆盖"),
		field.Int64("status").
			Default(0).
			Range(0, 5).
			Comment("0待下发，1等待分站回执，2待重试，3分站已保存，4不可重试失败，5过期"),
		field.Int64("attempt_count").
			Default(0).
			NonNegative().
			Comment("实际写入尝试次数，离线等待不计数，临时失败持续重试直到确认结果"),
	}
	fields = append(fields, noticeTaskDispatchFields()...)
	return append(fields, noticeTaskReceiptFields()...)
}

// noticeTaskReceiptFields 可空字段兼容旧任务；收到当前分站实例的对应回执才确认保存。
func noticeTaskReceiptFields() []ent.Field {
	return []ent.Field{
		field.String("attempt_id").
			Optional().
			Nillable().
			MaxLen(64).
			Comment("最近一次下发编号，拒绝其他尝试的回执，旧任务为空"),
		field.String("instance_id").
			Optional().
			Nillable().
			MaxLen(64).
			Comment("最近一次下发的通知实例，回执须匹配，旧任务为空"),
		field.Time("received_at").
			Optional().
			Nillable().
			SchemaType(map[string]string{dialect.Postgres: "timestamptz(3)"}).
			Comment("分站返回的首次保存时间，未确认时为空"),
	}
}

// noticeTaskDispatchFields 定义到期、占用及发送结果字段。
func noticeTaskDispatchFields() []ent.Field {
	return []ent.Field{
		field.Time("next_attempt_at").
			Default(time.Now).
			Optional().
			Nillable().
			SchemaType(map[string]string{dialect.Postgres: "timestamptz(3)"}).
			Comment("首次或下次下发时间，停止下发时为NULL"),
		field.Time("expires_at").
			Optional().
			Nillable().
			Immutable().
			SchemaType(map[string]string{dialect.Postgres: "timestamptz(3)"}).
			Comment("通知有效期，NULL永久有效"),
		field.Time("last_sent_at").
			Optional().
			Nillable().
			SchemaType(map[string]string{dialect.Postgres: "timestamptz(3)"}).
			Comment("最近开始写入WS的时间，不代表分站保存时间"),
		field.String("last_error").
			Default("").
			MaxLen(1000).
			Comment("最近下发错误，不保存密钥或原始连接错误"),
		field.String("lease_token").
			NotEmpty().
			MaxLen(64).
			Optional().
			Nillable().
			Comment("本次领取标识，结果更新须匹配"),
		field.Time("lease_until").
			Optional().
			Nillable().
			SchemaType(map[string]string{dialect.Postgres: "timestamptz(3)"}).
			Comment("占用截止时间，进程退出后最多1分钟可重新领取"),
	}
}

// Indexes 支持按状态、到期时间扫描待下发记录。
func (NoticeTask) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("status", "next_attempt_at", "id").
			StorageKey("idx_notice_task_due"),
	}
}

// Mixin 复用本服务的主键和创建更新时间。
func (NoticeTask) Mixin() []ent.Mixin {
	return []ent.Mixin{
		mixins.IDMixin{},
		mixins.TimeMixin{},
	}
}

// Annotations 设置独立表名和状态约束；由原 Ent 迁移入口处理，不执行数据修复。
func (NoticeTask) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.WithComments(true),
		schema.Comment("通知专用分发任务，不关联Agent节点"),
		entsql.Annotation{
			Table: "notice_task", // 与原 dispatch_task 分开。
			Checks: map[string]string{
				"notice_task_status_check": "status IN (0,1,2,3,4,5)", // 保持既有六种状态兼容。
			},
		},
	}
}
