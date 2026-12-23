package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
)

// AdminUser is a back-office account.
type AdminUser struct{ ent.Schema }

func (AdminUser) Annotations() []schema.Annotation { return table("t_user") }
func (AdminUser) Mixin() []ent.Mixin               { return []ent.Mixin{ids{}} }
func (AdminUser) Fields() []ent.Field {
	return []ent.Field{
		field.String("email").Unique(),
		field.String("password"), // bcrypt hash
		createdAt("ctime"),
		updatedAt("utime"),
	}
}
