package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"

	"oa.98ent.com/p9/common/entmixin"
	"oa.98ent.com/p9/operator-game/rpc/ent/intercept"
)

// GameCategory holds the schema definition for the GameCategory entity.
type GameCategory struct {
	ent.Schema
}

// Table of the GameCategory.
func (GameCategory) Table() string {
	return "game_category"
}

// Fields of the GameCategory.
func (GameCategory) Fields() []ent.Field {
	return []ent.Field{
		field.String("name").
			MaxLen(128).
			Comment("游戏分类名称").
			Optional(),
		field.JSON("name_i18n", map[string]string{}).
			Default(map[string]string{}).
			Comment("名称多语言").
			Optional(),
		field.String("category_code").
			MaxLen(64).
			Comment("游戏分类编码"),
		field.Int64("sort_no").
			Comment("排序号"),
		field.Int64("status").
			Default(1).
			Range(1, 2).
			Comment("状态 1-启用，2-禁用"),
	}
}

func (GameCategory) Mixin() []ent.Mixin {
	return []ent.Mixin{
		entmixin.IDMixin{},
		entmixin.OperatorCodeNotNullMixin{},
		entmixin.TimeMixin{},
		entmixin.UserFieldsMixin{},
	}
}

// Interceptors 定义游戏分类表查询隔离
func (GameCategory) Interceptors() []ent.Interceptor {
	return []ent.Interceptor{
		entmixin.RequiredOperatorCodeInterceptor(intercept.NewQuery),
	}
}

// Indexes of the GameCategory.
func (GameCategory) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("operator_code", "category_code").Unique(),
	}
}

func (GameCategory) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.WithComments(true),                 // 启用数据库字段注释
		schema.Comment("分站游戏分类表"),                 // 设置数据库表注释
		entsql.Annotation{Table: "game_category"}, // 设置数据库表名
	}
}
