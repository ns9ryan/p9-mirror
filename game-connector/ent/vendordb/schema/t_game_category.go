package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/mixin"
)

type gameCategoryCols struct{ mixin.Schema }

func (gameCategoryCols) Fields() []ent.Field {
	return []ent.Field{str("code"), str("name"), text("names"), num("weight"), num("status"), num("channel")}
}

type GameCategory struct{ ent.Schema }

func (GameCategory) Annotations() []schema.Annotation { return table("t_game_category") }
func (GameCategory) Mixin() []ent.Mixin               { return []ent.Mixin{ids{}, gameCategoryCols{}, audit{}} }

type GameCategoryDeleted struct{ ent.Schema }

func (GameCategoryDeleted) Annotations() []schema.Annotation { return table("t_game_category_deleted") }
func (GameCategoryDeleted) Mixin() []ent.Mixin {
	return []ent.Mixin{ids{}, gameCategoryCols{}, audit{}, deleted{}}
}
