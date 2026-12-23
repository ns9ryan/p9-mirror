package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"oa.98ent.com/p9/common/entmixin"
)

// GameCategory holds the schema definition for the GameCategory entity.
type GameTag struct {
	ent.Schema
}

// Table of the GameTag.
func (GameTag) Table() string {
	return "game_tag"
}

// Fields of the GameTag.
func (GameTag) Fields() []ent.Field {
	return []ent.Field{
		field.String("name").MaxLen(255).NotEmpty().Comment("标签名称"),
		field.JSON("name_i18n", map[string]string{}).Default(map[string]string{}).Comment("标签名称多语言"),
		field.JSON("match_keywords", []string{}).Default([]string{}).Comment("匹配关键字"),
		field.Int64("status").Range(1, 2).Comment("1.正常,2.暂停（暂停不参与匹配）"),
		field.Int64("sort_no").Comment("排序号"),
		field.JSON("source", map[string]interface{}{}).Default(map[string]interface{}{}).Optional().Comment("源数据"),
		field.Time("deleted_at").Optional(),
	}
}

func (GameTag) Edges() []ent.Edge {
	return []ent.Edge{
		// 标签关联的游戏关联关系，通过game_tag_relation中间表
		edge.To("game_tag_relations", GameTagRelation.Type),
	}
}

func (GameTag) Mixin() []ent.Mixin {
	return []ent.Mixin{
		entmixin.IDMixin{},
		entmixin.TimeMixin{},
		entmixin.UserFieldsMixin{},
	}
}

// Indexes 定义系统游戏标签表索引
func (GameTag) Indexes() []ent.Index {
	return []ent.Index{}
}
func (GameTag) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.WithComments(true),            // 启用数据库字段注释
		schema.Comment("系统游戏标签表"),            // 设置数据库表注释
		entsql.Annotation{Table: "game_tag"}, // 设置数据库表名
	}
}
