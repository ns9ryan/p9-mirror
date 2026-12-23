package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"oa.98ent.com/p9/common/entmixin"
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
		field.String("category_code").Comment("分类编码"),
		field.String("name").Optional().Comment("分类名称"),
		field.JSON("name_i18n", map[string]string{}).Default(map[string]string{}).Comment("名称多语言"),
		field.Int64("sort_no").Comment("排序号"),
		field.Int64("status").Range(1, 2).Comment("状态"),
		field.JSON("source", map[string]interface{}{}).Default(map[string]interface{}{}).Optional().Comment("源数据"),
		field.Time("deleted_at").Optional(),
	}
}

func (GameCategory) Mixin() []ent.Mixin {
	return []ent.Mixin{
		entmixin.IDMixin{},
		entmixin.TimeMixin{},
		entmixin.UserFieldsMixin{},
	}
}

// Indexes 定义系统游戏分类表索引
func (GameCategory) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("category_code").
			Unique().
			StorageKey("idx_game_category_code_active").
			Annotations(
				entsql.IndexWhere("deleted_at IS NULL"),
			),
	}
}

func (GameCategory) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.WithComments(true),                 // 启用数据库字段注释
		schema.Comment("系统游戏分类表"),                 // 设置数据库表注释
		entsql.Annotation{Table: "game_category"}, // 设置数据库表名
	}
}
