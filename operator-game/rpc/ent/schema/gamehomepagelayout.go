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

// GameHomepageLayout holds the schema definition for the GameHomepageLayout entity.
type GameHomepageLayout struct {
	ent.Schema
}

// Table of the GameHomepageLayout.
func (GameHomepageLayout) Table() string {
	return "game_homepage_layout"
}

// Fields of the GameHomepageLayout.
func (GameHomepageLayout) Fields() []ent.Field {
	return []ent.Field{
		field.String("code").
			MaxLen(64).
			Comment("版面编码：LOBBY大厅、ELECTRONIC电子版、SPORTS体育"),
		field.Int64("status").
			Range(1, 2).
			Comment("版面状态：1启用、2禁用"),
		field.JSON("sections", []*operator_game.Section{}).
			Default([]*operator_game.Section{}).
			Comment("首页组件配置JSON"),
	}
}

func (GameHomepageLayout) Mixin() []ent.Mixin {
	return []ent.Mixin{
		entmixin.IDMixin{},
		entmixin.OperatorCodeNotNullMixin{},
		entmixin.TimeMixin{},
		entmixin.UserFieldsMixin{},
	}
}

func (GameHomepageLayout) Interceptors() []ent.Interceptor {
	return []ent.Interceptor{
		entmixin.RequiredOperatorCodeInterceptor(intercept.NewQuery),
	}
}

// Indexes of the GameHomepageLayout.
func (GameHomepageLayout) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("operator_code", "code").Unique(),
	}
}

func (GameHomepageLayout) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.WithComments(true),                        // 启用数据库字段注释
		schema.Comment("分站首页版面配置表"),                      // 设置数据库表注释
		entsql.Annotation{Table: "game_homepage_layout"}, // 设置数据库表名
	}
}
