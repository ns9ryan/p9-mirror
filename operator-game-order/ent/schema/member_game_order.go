package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/google/uuid"

	"oa.98ent.com/p9/common/entmixin"
	"oa.98ent.com/p9/operator-game-order/ent/intercept"
)

// MemberGameOrder 定义会员游戏明细表结构
type MemberGameOrder struct {
	ent.Schema
}

// Fields 定义会员游戏明细表字段
func (MemberGameOrder) Fields() []ent.Field {
	return []ent.Field{

		// ==================== 订单标识与会员归属 ====================

		field.String("operator_code").
			NotEmpty().
			MaxLen(64).
			Immutable().
			Comment("所属厅业务编码"),

		field.String("order_no").
			NotEmpty().
			MaxLen(128).
			Immutable().
			Comment("P9内部订单号"),

		field.UUID("member_global_id", uuid.UUID{}).
			Immutable().
			Comment("CRM会员全局唯一标识"),

		// ==================== 游戏关联信息 ====================

		field.String("provider_code").
			NotEmpty().
			MaxLen(64).
			Immutable().
			Comment("游戏厂商编码"),

		field.String("category_code").
			NotEmpty().
			MaxLen(64).
			Immutable().
			Comment("游戏分类编码"),

		field.String("game_code").
			NotEmpty().
			MaxLen(128).
			Immutable().
			Comment("游戏编码"),

		field.String("game_round_no").
			MaxLen(128).
			Optional().
			Nillable().
			Immutable().
			Comment("游戏局号"),

		// ==================== 投注与输赢, 按币种最小单位存储 ====================

		field.Int64("bet_amount").
			NonNegative().
			Immutable().
			Comment("投注金额"),

		field.Int64("member_win_loss").
			Optional().
			Nillable().
			Comment("会员净输赢, 正数盈利, 负数亏损, 零表示无输赢"),

		// ==================== 订单状态 ====================

		field.Int64("status").
			Default(1).
			Range(1, 3).
			SchemaType(map[string]string{
				dialect.Postgres: "smallint",
			}).
			Comment("订单状态: 1待结算, 2已结算, 3已取消"),

		field.Int64("version").
			Positive().
			Comment("订单状态版本号"),

		// ==================== 钱包关联 ====================

		field.UUID("game_bet_operation_id", uuid.UUID{}).
			Optional().
			Nillable().
			Immutable().
			Comment("GameBet钱包操作唯一标识"),

		// ==================== 业务时间 ====================

		field.Time("bet_at").
			Immutable().
			SchemaType(map[string]string{
				dialect.Postgres: "timestamptz(3)",
			}).
			Comment("投注时间"),

		field.Time("settled_at").
			Optional().
			Nillable().
			SchemaType(map[string]string{
				dialect.Postgres: "timestamptz(3)",
			}).
			Comment("结算时间"),
	}
}

// Indexes 定义会员游戏明细表索引
func (MemberGameOrder) Indexes() []ent.Index {
	return []ent.Index{

		// 同一个厅的P9内部订单号唯一
		index.Fields("operator_code", "order_no").
			Unique().
			StorageKey("uk_member_game_order_operator_order"),

		// 查询厅内游戏明细, 支持按投注时间排序分页
		index.Fields("operator_code", "bet_at", "id").
			StorageKey("idx_member_game_order_bet"),

		// 查询指定会员的游戏明细
		index.Fields("operator_code", "member_global_id", "bet_at", "id").
			StorageKey("idx_member_game_order_member_bet"),

		// 按订单状态查询游戏明细
		index.Fields("operator_code", "status", "bet_at", "id").
			StorageKey("idx_member_game_order_status_bet"),

		// 按游戏厂商查询游戏明细
		index.Fields("operator_code", "provider_code", "bet_at", "id").
			StorageKey("idx_member_game_order_provider_bet"),

		// 按游戏分类查询游戏明细
		index.Fields("operator_code", "category_code", "bet_at", "id").
			StorageKey("idx_member_game_order_category_bet"),

		// 按游戏查询游戏明细
		index.Fields("operator_code", "game_code", "bet_at", "id").
			StorageKey("idx_member_game_order_game_bet"),

		// 按结算时间查询及排序分页
		index.Fields("operator_code", "settled_at", "id").
			StorageKey("idx_member_game_order_settled"),
	}
}

// Mixin 定义会员游戏明细表公共字段
func (MemberGameOrder) Mixin() []ent.Mixin {
	return []ent.Mixin{
		entmixin.IDMixin{},
		entmixin.TimeMixin{},
	}
}

// Interceptors 定义会员游戏明细表查询隔离
func (MemberGameOrder) Interceptors() []ent.Interceptor {
	return []ent.Interceptor{
		entmixin.RequiredOperatorCodeInterceptor(intercept.NewQuery),
	}
}

// Hooks 定义会员游戏明细表写入隔离
func (MemberGameOrder) Hooks() []ent.Hook {
	return []ent.Hook{
		entmixin.RequiredOperatorCodeHook(),
	}
}

// Annotations 定义会员游戏明细表数据库注解
func (MemberGameOrder) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.WithComments(true),
		schema.Comment("会员游戏明细表"),
		entsql.Annotation{
			Table: "member_game_order",
		},
	}
}
