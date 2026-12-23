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

// GameChannel holds the schema definition for the GameChannel entity.
type GameChannel struct {
	ent.Schema
}

// Table of the GameChannel.
func (GameChannel) Table() string {
	return "game_channel"
}

// Fields of the GameChannel.
func (GameChannel) Fields() []ent.Field {
	return []ent.Field{
		field.String("channel_code").
			MaxLen(64).
			Comment("渠道编码"),
		field.String("name").
			MaxLen(128).
			Comment("游戏渠道名称").
			Optional(),
		field.Int64("sort_no").
			Comment("排序号"),
		field.Int64("load_type").
			Comment("加载类型"),
		field.JSON("category_list", []string{}).
			Default([]string{}).Optional().
			Comment("分类列表"),
		field.Int64("status").
			Default(1).
			Range(1, 2).
			Comment("状态 1-启用，2-禁用"),
	}
}

func (GameChannel) Mixin() []ent.Mixin {
	return []ent.Mixin{
		entmixin.IDMixin{},
		entmixin.OperatorCodeNotNullMixin{},
		entmixin.TimeMixin{},
		entmixin.UserFieldsMixin{},
	}
}

func (GameChannel) Interceptors() []ent.Interceptor {
	return []ent.Interceptor{
		entmixin.RequiredOperatorCodeInterceptor(intercept.NewQuery),
	}
}

// Indexes of the GameChannel.
func (GameChannel) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("operator_code", "channel_code").Unique(),
	}
}

func (GameChannel) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.WithComments(true),                // 启用数据库字段注释
		schema.Comment("分站游戏渠道表"),                // 设置数据库表注释
		entsql.Annotation{Table: "game_channel"}, // 设置数据库表名
	}
}
