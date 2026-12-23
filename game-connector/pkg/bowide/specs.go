package bowide

import (
	"context"
	"fmt"

	"oa.98ent.com/p9/game-connector/ent/vendordb/game"
	"oa.98ent.com/p9/game-connector/ent/vendordb/vendor"
	"oa.98ent.com/p9/game-connector/pkg/infra/db"
)

// Columns are those of the live ns9-game-vendor schema (checked against information_schema).

var audit = []Col{{"update_utype", Int}, {"update_uid", Int}, {"updates", Int}, {"update_at", Int}, {"create_utype", Int}, {"create_uid", Int}, {"create_at", Int}}

func cols(lead []Col, tail ...Col) []Col {
	out := append([]Col{}, lead...)
	out = append(out, audit...)
	return append(out, tail...)
}

// Category: game categories. Legacy quirk kept on purpose: the duplicate check compares the
// existing *name* with the requested *code*.
var Category = Spec{
	Name: "GameCategory", Noun: "game category", Table: "t_game_category", Deleted: "t_game_category_deleted",
	Cols:          cols([]Col{{"code", Str}, {"name", Str}, {"names", JSON}, {"weight", Int}, {"status", Int}, {"channel", Int}}),
	CreateInvalid: "CreateGameCategoryTable param invalid",
	Check:         func(p Params) bool { return p.Str("code") != "" && p.Str("name") != "" },
	Keep:          []string{"code", "name"},
	Dup:           &Dup{Col: "name", Field: "code", Msg: func(string) string { return "game table exited" }},
	ByCode:        true,
}

// Group: game groups (a vendor's games within a category).
var Group = Spec{
	Name: "GameGroup", Noun: "game group", Table: "t_game_group", Deleted: "t_game_group_deleted",
	Cols: cols([]Col{{"cat_id", Int}, {"ven_id", Int}, {"code", Str}, {"name", Str}, {"currencies", JSON}, {"load_type", Int},
		{"status", Int}, {"notes", Str}, {"extra", JSON}, {"game_count", Int}, {"weight", Int}}),
	CreateInvalid: "CreateGameGroup param invalid",
	Check: func(p Params) bool {
		return p.Int("cat_id") > 0 && p.Int("ven_id") > 0 && p.Str("code") != "" && p.Str("name") != ""
	},
	Keep:   []string{"code", "cat_id", "ven_id", "name", "currencies"},
	Dup:    &Dup{Col: "name", Field: "name", Msg: func(string) string { return "game group already exists" }},
	ByCode: true,
}

// Channel: game channels. Unlike the others it stamps update_at itself, refuses a code that
// belongs to another channel, refuses to delete a channel still in use, and archives with
// delete_at in milliseconds.
var Channel = Spec{
	Name: "GameChannel", Noun: "game channel", Table: "t_game_channel", Deleted: "t_game_channel_deleted",
	Cols: cols([]Col{{"code", Str}, {"name", Str}, {"currency", Str}, {"weight", Int}, {"status", Int}, {"extra", JSON}},
		Col{"load_type", Int}),
	CreateInvalid: "CreateGameChannel param invalid: code and name are required",
	Check:         func(p Params) bool { return p.Str("code") != "" && p.Str("name") != "" },
	Keep:          []string{"code", "name", "currency", "load_type", "weight", "status", "extra"},
	StatusFromReq: true,
	Dup:           &Dup{Col: "code", Field: "code", Msg: func(code string) string { return "game channel code existed: " + code }},
	ByCode:        true, RenameCheck: true,
	RenameMsg:      func(code string) string { return "game channel code existed: " + code },
	ServerStamp:    true,
	DeleteAtMillis: true,
	BeforeDelete: func(ctx context.Context, d *db.Vendor, id int64) error {
		// a vendor or game that still points at the channel would be left with a dangling chan_id
		vendors, err := d.Vendor.Query().Where(vendor.ChanID(id)).Count(ctx)
		if err != nil {
			return fmt.Errorf("DeleteGameChannel|%v", err)
		}
		games, err := d.Game.Query().Where(game.ChanID(id)).Count(ctx)
		if err != nil {
			return fmt.Errorf("DeleteGameChannel|%v", err)
		}
		if vendors+games > 0 {
			return fmt.Errorf("game channel in use by %d vendors and %d games", vendors, games)
		}
		return nil
	},
}

// Vendor: game vendors (the display records, not the credentials in t_vendor_config).
// Create stores the request id when one is given and requires notes (legacy rule).
var Vendor = Spec{
	Name: "Vendor", Noun: "vendor", Table: "t_vendor", Deleted: "t_vendor_deleted",
	Cols: cols([]Col{{"code", Str}, {"abbr", Str}, {"name", Str}, {"status", Int}, {"notes", Str}, {"weight", Int},
		{"settings", JSON}, {"extra", JSON}}, Col{"ips", JSON}, Col{"chan_id", Int}, Col{"logo", Str}),
	CreateInvalid: "CreateVendorsTable param invalid",
	Check: func(p Params) bool {
		return p.Str("code") != "" && p.Str("abbr") != "" && p.Str("name") != "" && p.Str("notes") != ""
	},
	Keep:   []string{"chan_id", "code", "abbr", "name", "notes", "ips", "logo"},
	KeepID: true,
	Dup:    &Dup{Col: "code", Field: "code", Msg: func(string) string { return "vendor table exited" }},
	ByCode: true,
}

// Game: the games themselves. Only delete (archive) and the column list are shared with the engine;
// create, update, list and the CSV update have their own rules (see package bogame). Timestamps are
// the camel-case createAt/updateAt columns, and the legacy delete message is kept.
var Game = Spec{
	Name: "Game", Noun: "game", Table: "t_game", Deleted: "t_game_deleted",
	NotFound: "game table none exited",
	Cols: []Col{{"cat_id", Int}, {"group_id", Int}, {"ven_id", Int}, {"code", Str}, {"name", Str}, {"image", Str},
		{"currencies", JSON}, {"status", Int}, {"ven_props", JSON}, {"ven_name", Str}, {"ven_key", Str}, {"ven_game_cat", Str},
		{"ven_game_id", Str}, {"extra", JSON}, {"createAt", Int}, {"updateAt", Int}, {"chan_id", Int}, {"load_type", Int}},
}
