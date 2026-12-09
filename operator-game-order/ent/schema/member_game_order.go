package schema

import "entgo.io/ent"

// MemberGameOrder holds the schema definition for the MemberGameOrder entity.
type MemberGameOrder struct {
	ent.Schema
}

// Fields of the MemberGameOrder.
func (MemberGameOrder) Fields() []ent.Field {
	return nil
}

// Edges of the MemberGameOrder.
func (MemberGameOrder) Edges() []ent.Edge {
	return nil
}
