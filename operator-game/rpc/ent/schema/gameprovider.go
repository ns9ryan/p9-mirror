package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"

	"oa.98ent.com/p9/common/entmixin"
	"oa.98ent.com/p9/operator-game/rpc/ent/intercept"
	"oa.98ent.com/p9/operator-game/rpc/pb/operator_game"
)

// GameProvider holds the schema definition for the GameProvider entity.
type GameProvider struct {
	ent.Schema
}

// Table of the GameProvider.
func (GameProvider) Table() string {
	return "game_provider"
}

// Fields of the GameProvider.
func (GameProvider) Fields() []ent.Field {
	return []ent.Field{
		field.String("provider_code").
			MaxLen(64).
			Comment("游戏提供商编码"),
		field.String("name").
			MaxLen(128).
			Comment("游戏提供商名称").
			Optional(),
		field.String("channel_code").
			MaxLen(64).
			Comment("渠道编码").
			Optional(),
		field.String("abbreviation").
			MaxLen(64).
			Comment("缩写").
			Optional(),
		field.String("logo_url").
			MaxLen(256).
			Comment("游戏提供商Logo URL").
			Optional(),
		field.JSON("settings", &operator_game.GameProviderSettings{}).
			Optional().
			Comment("区域限制"),
		field.Int64("sort_no").
			Comment("排序号"),
		field.Int64("status").
			Default(1).
			Range(1, 2).
			Comment("状态 1-启用，2-禁用"),
	}
}

func (GameProvider) Mixin() []ent.Mixin {
	return []ent.Mixin{
		entmixin.IDMixin{},
		entmixin.OperatorCodeNotNullMixin{},
		entmixin.TimeMixin{},
		entmixin.UserFieldsMixin{},
	}
}

// Interceptors 定义游戏供应商表查询隔离
func (GameProvider) Interceptors() []ent.Interceptor {
	return []ent.Interceptor{
		entmixin.RequiredOperatorCodeInterceptor(intercept.NewQuery),
	}
}

// Indexes of the GameProvider.
func (GameProvider) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("operator_code", "provider_code").Unique(),
	}
}

func (GameProvider) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.WithComments(true),                 // 启用数据库字段注释
		schema.Comment("分站游戏供应商表"),                // 设置数据库表注释
		entsql.Annotation{Table: "game_provider"}, // 设置数据库表名
	}
}
