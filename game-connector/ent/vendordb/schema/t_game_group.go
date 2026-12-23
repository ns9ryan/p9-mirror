package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/mixin"
)

type gameGroupCols struct{ mixin.Schema }

func (gameGroupCols) Fields() []ent.Field {
	return []ent.Field{num("cat_id"), num("ven_id"), str("code"), str("name"), text("currencies"), num("load_type"),
		num("status"), str("notes"), text("extra"), num("game_count"), num("weight")}
}

type GameGroup struct{ ent.Schema }

func (GameGroup) Annotations() []schema.Annotation { return table("t_game_group") }
func (GameGroup) Mixin() []ent.Mixin               { return []ent.Mixin{ids{}, gameGroupCols{}, audit{}} }

type GameGroupDeleted struct{ ent.Schema }

func (GameGroupDeleted) Annotations() []schema.Annotation { return table("t_game_group_deleted") }
func (GameGroupDeleted) Mixin() []ent.Mixin {
	return []ent.Mixin{ids{}, gameGroupCols{}, audit{}, deleted{}}
}
