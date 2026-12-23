package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"oa.98ent.com/p9/common/entmixin"
	"oa.98ent.com/p9/platform-game/rpc/pb/platform_game"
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
		field.String("code").Comment("版面编码：LOBBY大厅、ELECTRONIC电子版、SPORTS体育"),
		field.Int64("status").Range(1, 2).Comment("版面状态：1启用、2禁用"),
		field.JSON("sections", []platform_game.Section{}).Default([]platform_game.Section{}).Comment("首页组件配置JSON"),
	}
}

func (GameHomepageLayout) Mixin() []ent.Mixin {
	return []ent.Mixin{
		entmixin.IDMixin{},
		entmixin.TimeMixin{},
		entmixin.UserFieldsMixin{},
	}
}

// Indexes of the GameHomepageLayout.
func (GameHomepageLayout) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("code").Unique(),
	}
}

func (GameHomepageLayout) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.WithComments(true),                        // 启用数据库字段注释
		schema.Comment("分站首页版面配置表"),                      // 设置数据库表注释
		entsql.Annotation{Table: "game_homepage_layout"}, // 设置数据库表名
	}
}
