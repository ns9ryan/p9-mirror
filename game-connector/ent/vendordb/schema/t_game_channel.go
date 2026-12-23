package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/mixin"
)

type gameChannelCols struct{ mixin.Schema }

func (gameChannelCols) Fields() []ent.Field {
	return []ent.Field{str("code"), str("name"), str("currency"), num("weight"), num("status"), text("extra"), num("load_type")}
}

type GameChannel struct{ ent.Schema }

func (GameChannel) Annotations() []schema.Annotation { return table("t_game_channel") }
func (GameChannel) Mixin() []ent.Mixin               { return []ent.Mixin{ids{}, gameChannelCols{}, audit{}} }

type GameChannelDeleted struct{ ent.Schema }

func (GameChannelDeleted) Annotations() []schema.Annotation { return table("t_game_channel_deleted") }
func (GameChannelDeleted) Mixin() []ent.Mixin {
	return []ent.Mixin{ids{}, gameChannelCols{}, audit{}, deleted{}}
}
