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

// GameProvider holds the schema definition for the GameProvider entity.
type GameProvider struct {
	ent.Schema
}

// Table of the GameProvider.
func (GameProvider) Table() string {
	return "game_provider"
}

// Fields of the GameProvider.
func (GameProvider) Fields() []ent.Field {
	return []ent.Field{
		field.String("provider_code").Comment("供应商编码"),
		field.String("channel_code").Optional().Comment("渠道编码"),
		field.String("name").Optional().Comment("供应商名称"),
		field.String("abbreviation").Optional().Comment("缩写"),
		field.String("description").MaxLen(1024).Optional().Comment("描述"),
		field.String("logo_url").Optional().Comment("Logo URL"),
		field.Int64("sort_no").Comment("排序号"),
		field.Int64("status").Range(1, 2).Comment("状态"),
		field.JSON("settings", &platform_game.GameProviderSettings{}).Optional().Comment("区域限制"),
		field.JSON("source", map[string]interface{}{}).Default(map[string]interface{}{}).Optional().Comment("厂商源数据"),
		field.Time("deleted_at").Optional(),
	}
}

func (GameProvider) Mixin() []ent.Mixin {
	return []ent.Mixin{
		entmixin.IDMixin{},
		entmixin.TimeMixin{},
		entmixin.UserFieldsMixin{},
	}
}

// Indexes 定义系统游戏供应商表索引
func (GameProvider) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("provider_code").
			Unique().
			StorageKey("idx_game_provider_code_active").
			Annotations(
				entsql.IndexWhere("deleted_at IS NULL"),
			),
	}
}

func (GameProvider) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.WithComments(true),                 // 启用数据库字段注释
		schema.Comment("系统游戏供应商表"),                // 设置数据库表注释
		entsql.Annotation{Table: "game_provider"}, // 设置数据库表名
	}
}
