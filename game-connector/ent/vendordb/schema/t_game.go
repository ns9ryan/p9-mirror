package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"entgo.io/ent/schema/mixin"
)

type gameCols struct{ mixin.Schema }

func (gameCols) Fields() []ent.Field {
	return []ent.Field{num("cat_id"), num("group_id"), num("ven_id"), str("code"), str("name"), str("image"),
		text("currencies"), num("status"), text("ven_props"), str("ven_name"), str("ven_key"), str("ven_game_cat"),
		str("ven_game_id"), text("extra"),
		// the legacy columns are camel case
		field.Int64("create_at").StorageKey("createAt").Optional().Default(0),
		field.Int64("update_at").StorageKey("updateAt").Optional().Default(0),
		num("chan_id"), num("load_type")}
}

type Game struct{ ent.Schema }

func (Game) Annotations() []schema.Annotation { return table("t_game") }
func (Game) Mixin() []ent.Mixin               { return []ent.Mixin{ids{}, gameCols{}} }
func (Game) Indexes() []ent.Index {
	return []ent.Index{index.Fields("ven_key"), index.Fields("chan_id")}
}

type GameDeleted struct{ ent.Schema }

func (GameDeleted) Annotations() []schema.Annotation { return table("t_game_deleted") }
func (GameDeleted) Mixin() []ent.Mixin               { return []ent.Mixin{ids{}, gameCols{}, deleted{}} }
