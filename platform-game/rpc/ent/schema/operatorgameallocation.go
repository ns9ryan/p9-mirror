package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"oa.98ent.com/p9/common/entmixin"
)

// OperatorGameAllocation holds the schema definition for the OperatorGameAllocation entity.
type OperatorGameAllocation struct {
	ent.Schema
}

// Table of the OperatorGameAllocation.
func (OperatorGameAllocation) Table() string {
	return "operator_game_allocation"
}

// Fields of the OperatorGameAllocation.
func (OperatorGameAllocation) Fields() []ent.Field {
	return []ent.Field{
		field.String("type").Comment("资源类型：game/category/channel/provider/homepage_layout"),
		field.String("operator_code").Comment("分站编码"),
		field.String("code").Comment("资源编码"),
		field.String("name").Comment("资源名称"),
		field.Int16("status").Range(1, 2).Comment("状态：1=启用, 2=禁用"),
	}
}

func (OperatorGameAllocation) Mixin() []ent.Mixin {
	return []ent.Mixin{
		entmixin.IDMixin{},
		entmixin.TimeMixin{},
		entmixin.UserFieldsMixin{},
	}
}

// Indexes 定义分站游戏资源分配表索引（游戏）
func (OperatorGameAllocation) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("operator_code", "type", "code").
			Unique().
			StorageKey("idx_operator_resource_allocation_operator_code_type_code_unique"),
	}
}

func (OperatorGameAllocation) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.WithComments(true), // 启用数据库字段注释
		schema.Comment("分站游戏资源分配表（游戏、分类、渠道、版面、供应商）"),         // 设置数据库表注释
		entsql.Annotation{Table: "operator_game_allocation"}, // 设置数据库表名
	}
}
