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

// GameTag holds the schema definition for the GameTag entity.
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
		field.Int64("tag_id").Comment("总网标签ID"),
		field.String("name").MaxLen(255).NotEmpty().Comment("标签名称"),
		field.JSON("name_i18n", map[string]string{}).Default(map[string]string{}).Comment("标签名称多语言"),
		field.JSON("match_keywords", []string{}).Default([]string{}).Comment("匹配关键字"),
		field.Int64("status").Range(1, 2).Comment("1.正常,2.暂停（暂停不参与匹配）"),
		field.Int64("sort_no").Comment("排序号"),
	}
}

func (GameTag) Mixin() []ent.Mixin {
	return []ent.Mixin{
		entmixin.IDMixin{},
		entmixin.OperatorCodeNotNullMixin{},
		entmixin.TimeMixin{},
		entmixin.UserFieldsMixin{},
	}
}

func (GameTag) Interceptors() []ent.Interceptor {
	return []ent.Interceptor{
		entmixin.RequiredOperatorCodeInterceptor(intercept.NewQuery),
	}
}

// Indexes of the GameTag.
func (GameTag) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("operator_code", "tag_id").Unique(),
	}
}

func (GameTag) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.WithComments(true),            // 启用数据库字段注释
		schema.Comment("分站游戏标签表"),            // 设置数据库表注释
		entsql.Annotation{Table: "game_tag"}, // 设置数据库表名
	}
}
