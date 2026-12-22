package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"

	"oa.98ent.com/p9/common/entmixin"
)

// TaskGlobalConfig 定义任务全局配置表结构
type TaskGlobalConfig struct {
	ent.Schema
}

// Fields 定义任务全局配置字段
func (TaskGlobalConfig) Fields() []ent.Field {
	return []ent.Field{
		field.JSON("auto_level_ids", []int64{}).
			Default([]int64{}).
			Comment("会员自动层级过滤条件，使用自动层级ID列表"),

		field.JSON("fixed_level_ids", []int64{}).
			Default([]int64{}).
			Comment("会员固定层级过滤条件，使用固定层级ID列表"),

		field.Int("turnover_multiple").
			Default(0).
			Comment("完成任务需要的洗码倍数要求"),

		field.JSON("client_types", []int64{}).
			Default([]int64{}).
			Comment("支持的客户端类型（位运算）：1=PC_WEB，2=MOBILE_WEB，4=ANDROID_APP，8=IOS_APP"),

		// 是否限制同设备号领取一次
		field.Bool("limit_device").
			Default(false).
			Comment("是否限制同设备号领取一次"),

		field.Time("effect_time").
			Optional().
			Nillable().
			SchemaType(map[string]string{
				dialect.Postgres: "timestamptz(3)",
			}).
			Comment("任务生效时间"),

		field.Bool("status").
			Default(false).
			Comment("任务开关，是否启用会员任务系统"),

		field.String("timezone").
			MaxLen(64).
			Default("UTC").
			Comment("分站时区，如 Asia/Shanghai"),

		field.String("currency_code").
			MaxLen(64).
			Default("USDT").
			Comment("分站默认货币代码"),
	}
}

// Indexes 定义任务全局配置表索引
func (TaskGlobalConfig) Indexes() []ent.Index {
	return []ent.Index{
		// 每个厅有一条当前配置和待生效的全局配置
		index.Fields("operator_code").
			Unique().
			StorageKey("uk_task_global_config_operator"),
	}
}

// Mixin 定义任务全局配置表公共字段
func (TaskGlobalConfig) Mixin() []ent.Mixin {
	return []ent.Mixin{
		entmixin.IDMixin{},
		entmixin.TimeMixin{},
		entmixin.OperatorCodeNotNullMixin{},
	}
}

// Annotations 定义任务全局配置表数据库注解
func (TaskGlobalConfig) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.WithComments(true),                      // 启用数据库字段注释
		schema.Comment("任务全局配置表"),                      // 设置数据库表注释
		entsql.Annotation{Table: "task_global_config"}, // 设置数据库表名
	}
}
