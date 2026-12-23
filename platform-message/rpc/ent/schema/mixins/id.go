package mixins

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/mixin"
)

// IDMixin 通用主键字段。
type IDMixin struct {
	mixin.Schema
}

// Fields 定义 bigint 主键。
func (IDMixin) Fields() []ent.Field {
	return []ent.Field{
		field.Int64("id").
			SchemaType(map[string]string{
				dialect.Postgres: "bigint", // 与其他服务的主键类型保持一致。
			}).
			Comment("主键 ID"),
	}
}
