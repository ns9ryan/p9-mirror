package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"oa.98ent.com/p9/common/entmixin"
)

// Game holds the schema definition for the Game entity.
type Game struct {
	ent.Schema
}

// Table of the Game.
func (Game) Table() string {
	return "game"
}

// Fields of the Game.
func (Game) Fields() []ent.Field {
	return []ent.Field{
		field.String("game_code").Comment("游戏编码"),
		field.String("provider_key").Optional().Comment("供应商Key"),
		field.String("category_code").Optional().Comment("分类编码"),
		field.String("provider_code").Optional().Comment("供应商编码"),
		field.String("channel_code").Optional().Comment("渠道编码"),
		field.String("name").Optional().Comment("游戏名称"),
		field.String("image_url").Optional().Comment("图片URL"),
		field.Int64("sort_no").Comment("排序号"),
		field.Bool("supports_embed").Comment("支持嵌入"),
		field.Bool("supports_redirect").Comment("支持重定向"),
		field.Int64("status").Range(1, 2).Comment("状态"),
		field.JSON("currency_list", []string{}).Default([]string{"USDT"}).Optional().Comment("支持的货币列表"),
		field.JSON("source", map[string]interface{}{}).Default(map[string]interface{}{}).Optional().Comment("源数据"),
		field.Time("deleted_at").Optional(),
	}
}

func (Game) Mixin() []ent.Mixin {
	return []ent.Mixin{
		entmixin.IDMixin{},
		entmixin.TimeMixin{},
		entmixin.UserFieldsMixin{},
	}
}

// Indexes 定义系统游戏表索引
func (Game) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("game_code").
			Unique().
			StorageKey("idx_game_code_active").
			Annotations(
				entsql.IndexWhere("deleted_at IS NULL"),
			),
	}
}

func (Game) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.WithComments(true),        // 启用数据库字段注释
		schema.Comment("系统游戏表"),          // 设置数据库表注释
		entsql.Annotation{Table: "game"}, // 设置数据库表名
	}
}
