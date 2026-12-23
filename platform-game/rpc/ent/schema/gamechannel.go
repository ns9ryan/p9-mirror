package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"oa.98ent.com/p9/common/entmixin"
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
		field.String("channel_code").Comment("渠道code"),
		field.String("name").Optional().Comment("渠道名称"),
		field.Int64("sort_no").Comment("排序号"),
		field.Int64("load_type").Comment("加载类型：1.内嵌,2.跳转"),
		field.JSON("category_list", []string{}).Default([]string{}).Optional().Comment("分类列表"),
		field.Int64("status").Range(1, 2).Comment("状态"),
		field.JSON("source", map[string]interface{}{}).Default(map[string]interface{}{}).Optional().Comment("源数据"),
		field.Time("deleted_at").Optional(),
	}
}

func (GameChannel) Mixin() []ent.Mixin {
	return []ent.Mixin{
		entmixin.IDMixin{},
		entmixin.TimeMixin{},
		entmixin.UserFieldsMixin{},
	}
}

// Indexes 定义系统游戏渠道表索引
func (GameChannel) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("channel_code").
			Unique().
			StorageKey("idx_game_channel_code_active").
			Annotations(
				entsql.IndexWhere("deleted_at IS NULL"),
			),
	}
}

func (GameChannel) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.WithComments(true),                // 启用数据库字段注释
		schema.Comment("系统游戏渠道表"),                // 设置数据库表注释
		entsql.Annotation{Table: "game_channel"}, // 设置数据库表名
	}
}
