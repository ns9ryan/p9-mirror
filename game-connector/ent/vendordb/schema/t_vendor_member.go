package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

type VendorMember struct{ ent.Schema }

func (VendorMember) Annotations() []schema.Annotation { return table("t_vendor_member") }
func (VendorMember) Mixin() []ent.Mixin               { return []ent.Mixin{ids{}} }
func (VendorMember) Fields() []ent.Field {
	return []ent.Field{field.String("vendor_code"), field.Int64("user_id"), field.Int64("currency").Default(0), createdAt("create_at")}
}
func (VendorMember) Indexes() []ent.Index {
	return []ent.Index{index.Fields("vendor_code", "user_id").Unique()}
}
