package schema

import (
	"context"
	"time"

	"oa.98ent.com/p9/common/entmixin"
	"oa.98ent.com/p9/operator-activity/ent/intercept"

	"entgo.io/ent"
	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// ActivityCheckinRecord 活动签到记录表
type ActivityCheckinRecord struct{ ent.Schema }

func (ActivityCheckinRecord) Fields() []ent.Field {
	return []ent.Field{
		field.Int64("activity_id").Comment("关联活动 ID"),

		field.String("member_code").NotEmpty().MaxLen(12).Comment("会员编码"),

		field.Int64("member_id").Default(0).Comment("会员 ID"),

		field.Int64("agent_id").Default(0).Comment("会员所属代理 ID，无代理为 0"),

		field.String("calendar_day").MaxLen(20).NotEmpty().
			Comment("签到日历日期 YYYY-MM-DD（测试模式为桶编号），幂等键"),

		field.Int("cycle_round").Default(1).Positive().Comment("第几个循环周期（从1开始）"),

		field.Int("day_of_cycle").Default(1).Positive().
			Comment("周期内第几天（1-based；连续=当前连续天数，累计=累计次数）"),

		field.Int("consecutive_streak").Default(0).NonNegative().
			Comment("当前连续签到天数（连续模式用；累计模式为0）"),

		field.Int("cumulative_count").Default(0).NonNegative().
			Comment("当前周期内累计签到次数（累计模式用；连续模式为0）"),

		field.Time("signed_at").Default(time.Now).
			Comment("签到时间（带时区，timestamptz）"),

		field.String("order_no").MaxLen(64).Default("").
			Comment("关联奖励订单号，无奖励/待领取时为空"),

		field.Int16("status").Default(1).
			SchemaType(map[string]string{
				dialect.Postgres: "smallint",
			}).
			Comment("签到状态: 1=已签到(奖励已创建), 2=已签到(无奖励/奖励条件未满足)"),
	}
}

func (ActivityCheckinRecord) Indexes() []ent.Index {
	return []ent.Index{
		// 每天每活动只能签到一次
		index.Fields("operator_code", "activity_id", "member_code", "calendar_day").
			Unique().
			StorageKey("uk_checkin_record_once_per_day"),
		// 查询周期内签到记录
		index.Fields("operator_code", "activity_id", "member_code", "cycle_round").
			StorageKey("idx_checkin_record_cycle"),
	}
}

func (ActivityCheckinRecord) Mixin() []ent.Mixin {
	return []ent.Mixin{
		entmixin.IDMixin{},
		entmixin.TimeMixin{},
		entmixin.OperatorCodeNotNullMixin{},
	}
}

// Interceptors 定义签到记录表查询隔离
func (ActivityCheckinRecord) Interceptors() []ent.Interceptor {
	return []ent.Interceptor{
		intercept.TraverseFunc(func(ctx context.Context, q intercept.Query) error {
			entmixin.FilterOperatorCode(ctx, q)
			return nil
		}),
	}
}

// Annotations 定义签到记录表数据库注解
func (ActivityCheckinRecord) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.WithComments(true),
		schema.Comment("活动签到记录表"),
		entsql.Annotation{
			Table: "activity_checkin_record",
		},
	}
}
