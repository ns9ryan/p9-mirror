package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// ActivityOrderStatsIdempotent 映射 Doris activity_order_stats_idempotent 表（Unique Model MoW）。
// 用途：CDC 幂等去重记录（platform-accumulator 写入），operator-report 侧用于
// 排查与离线对账（如 claim_member_count 修正、Redis 清空后的兜底核对）。
type ActivityOrderStatsIdempotent struct {
	ent.Schema
}

// Fields 定义 ActivityOrderStatsIdempotent 的字段
func (ActivityOrderStatsIdempotent) Fields() []ent.Field {
	return []ent.Field{
		// ==================== Unique KEY（幂等主键） ====================
		field.String("operator_code").
			NotEmpty().
			MaxLen(32).
			Comment("分站编码"),

		field.String("order_no").
			NotEmpty().
			MaxLen(64).
			Comment("业务订单号（业务唯一，跨分片安全），幂等主键"),

		field.Int8("from_status").
			Comment("变更前状态（INSERT 事件为 0）"),

		field.Int8("to_status").
			Comment("变更后状态"),

		// ==================== 记录元数据 ====================
		field.Int64("order_id").
			Comment("activity_order.id，冗余保留用于关联源表排查"),

		field.String("member_code").
			MaxLen(12).
			Comment("会员编码，用于 claim_member_count 去重查询"),

		field.Int64("activity_id").
			Comment("冗余活动 ID，便于去重查询和排查"),

		field.Int64("rewards_total").
			Comment("订单金额（最小货币单位），冗余保留用于从幂等表独立核算 delta 表"),

		field.Time("processed_at").
			SchemaType(map[string]string{
				"mysql": "datetime",
				"doris": "datetime",
			}).
			Comment("处理时间"),
	}
}

// Indexes 定义 ActivityOrderStatsIdempotent 的索引
func (ActivityOrderStatsIdempotent) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("operator_code", "order_no"),
		index.Fields("operator_code", "activity_id", "member_code"),
	}
}

// Annotations 返回表级别注解
func (ActivityOrderStatsIdempotent) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.Annotation{
			Table: "activity_order_stats_idempotent",
		},
		schema.Comment("CDC 幂等去重表，防止 Kafka 消息重投导致重复计算"),
	}
}

// Mixin 禁用默认自增主键（Doris Unique Model 复合主键）
func (ActivityOrderStatsIdempotent) Mixin() []ent.Mixin {
	return []ent.Mixin{}
}
