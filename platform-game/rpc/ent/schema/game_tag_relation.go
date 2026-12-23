package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"oa.98ent.com/p9/common/entmixin"
)

// GameTagRelation 标签游戏关联关系表，用于解构TagGameRelation的嵌套结构
type GameTagRelation struct {
	ent.Schema
}

// Table of the GameTagRelation.
func (GameTagRelation) Table() string {
	return "game_tag_relation"
}

// Fields of the GameTagRelation.
func (GameTagRelation) Fields() []ent.Field {
	return []ent.Field{
		field.Int64("tag_id").
			Positive().
			Comment("标签ID - 关联game_tag.id"),

		field.String("category_code").
			MaxLen(64).
			Comment("分类编码 - 来自TagGameRelation.CategoryCode"),

		field.String("provider_code").
			MaxLen(64).
			Comment("供应商编码 - 来自TagGameProvider.ProviderCode"),

		field.String("game_code").
			MaxLen(64).
			Comment("游戏编码 - 来自TagGameProvider.GameCodes[]"),
	}
}

func (GameTagRelation) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("tag", GameTag.Type).
			Ref("game_tag_relations").
			Field("tag_id").
			Unique().
			Required(),
	}
}

// Mixin of the GameTagRelation.
func (GameTagRelation) Mixin() []ent.Mixin {
	return []ent.Mixin{
		entmixin.IDMixin{},
		entmixin.TimeMixin{},
	}
}

// Indexes 定义标签游戏关联表索引
func (GameTagRelation) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("tag_id", "category_code", "provider_code", "game_code").
			Unique().
			StorageKey("uk_game_tag_relation_composite"),

		// 快速查询某个tag的关联关系
		index.Fields("tag_id").
			StorageKey("idx_game_tag_relation_tag"),

		// 快速查询某个game的所有标签关联
		index.Fields("game_code").
			StorageKey("idx_game_tag_relation_game"),

		// 快速查询某个category的关联关系
		index.Fields("category_code").
			StorageKey("idx_game_tag_relation_category"),
	}
}

func (GameTagRelation) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.WithComments(true),                     // 启用数据库字段注释
		schema.Comment("标签游戏关联关系表"),                   // 设置数据库表注释
		entsql.Annotation{Table: "game_tag_relation"}, // 设置数据库表名
	}
}
