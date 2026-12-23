package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"entgo.io/ent/schema/mixin"
)

type trackStrings struct{ mixin.Schema }

func (trackStrings) Fields() []ent.Field {
	names := []string{"int_transaction_id", "ext_transaction_id", "wallet_log_id", "round_id", "error_reason", "user_id",
		"order_id", "currency", "trans_type", "game_cat_id", "game_id", "game_key", "shoe_id", "last_int_trans_id"}
	fields := make([]ent.Field, len(names))
	for i, n := range names {
		fields[i] = field.String(n).Default("")
	}
	return fields
}

// GameOrderTrack is the audit trail of wallet operations; trans_type is empty on audit-only rows.
type GameOrderTrack struct{ ent.Schema }

func (GameOrderTrack) Annotations() []schema.Annotation { return table("t_game_order_track") }
func (GameOrderTrack) Mixin() []ent.Mixin               { return []ent.Mixin{ids{}, trackStrings{}} }
func (GameOrderTrack) Fields() []ent.Field {
	return []ent.Field{
		field.Text("request_data").Optional().Nillable(),
		field.Text("response_data").Optional().Nillable(),
		field.Int64("amount").Default(0),
		field.Int64("balance").Default(0),
		field.Int64("balance_new").Default(0),
		field.Int64("status").Default(0), // 1=unsettled, 2=cancelled, 3=settled
		createdAt("create_at"),
		updatedAt("update_at"),
	}
}
func (GameOrderTrack) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("user_id", "ext_transaction_id", "create_at"),
		index.Fields("user_id", "round_id", "create_at"),
		index.Fields("user_id", "order_id", "create_at"),
	}
}
