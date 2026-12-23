package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/index"
)

// SoftSwissExtra records the free spins / chips / bonus grants made through the SoftSwiss Issue route.
type SoftSwissExtra struct{ ent.Schema }

func (SoftSwissExtra) Annotations() []schema.Annotation { return table("t_softswiss_extra") }
func (SoftSwissExtra) Mixin() []ent.Mixin               { return []ent.Mixin{ids{}} }
func (SoftSwissExtra) Fields() []ent.Field {
	return []ent.Field{str("issue_id"), str("type"), str("user_id"), num("quantity"), str("status")}
}
func (SoftSwissExtra) Indexes() []ent.Index { return []ent.Index{index.Fields("issue_id")} }
