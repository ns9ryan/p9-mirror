package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
)

type VendorConfig struct{ ent.Schema }

func (VendorConfig) Annotations() []schema.Annotation { return table("t_vendor_config") }
func (VendorConfig) Mixin() []ent.Mixin               { return []ent.Mixin{ids{}} }
func (VendorConfig) Fields() []ent.Field {
	return []ent.Field{
		field.String("code").Unique(),
		field.Text("settings").Optional(), // vendor API credentials, JSON
		field.String("notes").Optional(),
		updatedAt("update_at"),
		createdAt("create_at"),
	}
}
