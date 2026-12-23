package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// ActivityOrderStatsDelta 映射 Doris activity_order_stats_delta 表（Aggregate Model SUM）。
// 只用于查询，不做写入（写入由 platform-accumulator Stream Load 完成）。
// Doris Aggregate Model 在存储层自动 SUM，查询时再加 GROUP BY SUM 即可。
type ActivityOrderStatsDelta struct {
	ent.Schema
}

// Fields 定义 ActivityOrderStatsDelta 的字段
func (ActivityOrderStatsDelta) Fields() []ent.Field {
	return []ent.Field{
		// ==================== Aggregate KEY（维度） ====================
		field.String("operator_code").
			NotEmpty().
			MaxLen(32).
			Comment("分站编码"),

		field.Int64("activity_id").
			Comment("活动 ID"),

		// ==================== 度量列（全部 SUM，支持负数） ====================
		field.Int64("unclaimed_amount").
			Default(0).
			Comment("未领取金额增量（最小货币单位）；建单+，终态-"),

		field.Int64("pending_audit_amount").
			Default(0).
			Comment("待审核金额增量；建单(status=1)+，审核完成-"),

		field.Int64("rejected_amount").
			Default(0).
			Comment("已拒绝金额增量；审核拒绝(1→3)+"),

		field.Int64("claimed_amount").
			Default(0).
			Comment("已领取金额增量；status=5/8+"),

		field.Int64("claimed_order_count").
			Default(0).
			Comment("已领取订单数增量；status=5/8+"),

		field.Int64("claim_member_count").
			Default(0).
			Comment("领取会员数增量（已去重）"),

		field.Int64("expired_amount").
			Default(0).
			Comment("已过期金额增量；status=6+"),

		field.Int64("risk_blocked_amount").
			Default(0).
			Comment("风控拦截金额增量（预留）"),
	}
}

// Indexes 定义 ActivityOrderStatsDelta 的索引
func (ActivityOrderStatsDelta) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("operator_code", "activity_id"),
	}
}

// Annotations 返回表级别注解
func (ActivityOrderStatsDelta) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.Annotation{
			Table: "activity_order_stats_delta",
		},
		schema.Comment("活动统计增量流水表（Doris Aggregate Model SUM，正数加、负数减）"),
	}
}

// Mixin 禁用默认自增主键（Doris Aggregate Model 无单列主键）
func (ActivityOrderStatsDelta) Mixin() []ent.Mixin {
	return []ent.Mixin{}
}
