// Package hqsync answers hq-bo's catalog pulls (vendors.VendorGameService): it reads the game, vendor,
// category, group and channel tables, their *_deleted archives and the vendor code mappings, and fills
// the protobuf responses. hq-bo copies the result into the shared tables, so the field mapping is a
// contract; the odd parts are legacy behavior kept on purpose and marked below.
//
// Every method returns a response and never an error: failures are reported inside the response with
// a code (SUCCESS 0, PARAM_ERROR 10001, NOT_FOUND 10002, INTERNAL_ERROR 10003), as the legacy server did.
package hqsync

import (
	"context"
	"encoding/json"
	"fmt"

	"oa.98ent.com/p9/game-connector/pkg/bowide"
	"oa.98ent.com/p9/game-connector/pkg/infra/db"
	pb "oa.98ent.com/p9/game-connector/rpc/pb/vendorgame"

	entsql "entgo.io/ent/dialect/sql"
	"github.com/zeromicro/go-zero/core/logx"
)

type Reader struct {
	db *db.Vendor
}

func New(v *db.Vendor) *Reader { return &Reader{db: v} }

const (
	ok       = int64(pb.ErrorCode_SUCCESS)
	paramErr = int64(pb.ErrorCode_PARAM_ERROR)
	notFound = int64(pb.ErrorCode_NOT_FOUND)
	internal = int64(pb.ErrorCode_INTERNAL_ERROR)
)

// ---- value helpers: rows come back as map[string]any (see bowide.ReadAll) ----

type row = map[string]any

func i64(r row, k string) int64  { v, _ := r[k].(int64); return v }
func u32(r row, k string) uint32 { return uint32(i64(r, k)) }
func str(r row, k string) string { v, _ := r[k].(string); return v }

// strMap turns a JSON object into the proto's map<string,string>. A string passes through; any other
// value (list, object, number, bool) is JSON-encoded, so consumers can json.Unmarshal it. (Formatting
// with %v would turn ["JP"] into "[JP]", which is not JSON.)
func strMap(v any) map[string]string {
	m, _ := v.(map[string]any)
	out := make(map[string]string, len(m))
	for k, val := range m {
		if s, isStr := val.(string); isStr {
			out[k] = s
			continue
		}
		b, err := json.Marshal(val)
		if err != nil {
			out[k] = fmt.Sprintf("%v", val)
			continue
		}
		out[k] = string(b)
	}
	return out
}

func strList(v any) []string {
	l, _ := v.([]any)
	if l == nil {
		return nil
	}
	out := make([]string, 0, len(l))
	for _, e := range l {
		s, _ := e.(string)
		out = append(out, s)
	}
	return out
}

// nameEntries turns the category "names" JSON (a list of objects) into []NameEntry, formatting every
// value with %v. A missing value stays nil.
func nameEntries(v any) []*pb.NameEntry {
	l, isList := v.([]any)
	if !isList {
		return nil
	}
	out := make([]*pb.NameEntry, 0, len(l))
	for _, e := range l {
		m, _ := e.(map[string]any)
		vals := make(map[string]string, len(m))
		for k, val := range m {
			vals[k] = fmt.Sprintf("%v", val)
		}
		out = append(out, &pb.NameEntry{Values: vals})
	}
	return out
}

func (r *Reader) all(ctx context.Context, table string, cols []bowide.Col, where ...*entsql.Predicate) ([]row, error) {
	rows, err := bowide.ReadAll(ctx, r.db, table, cols, where...)
	if err != nil {
		logx.WithContext(ctx).Errorf("hqsync read %s: %v", table, err)
	}
	return rows, err
}

// ---- games ----

// allowedVenCodes are the vendor codes GetGame accepts as a filter (legacy list).
var allowedVenCodes = map[string]bool{"ORANGE": true, "LUCKOAI": true, "GL": true, "BETBY": true, "DBLIVE": true}

// GetGame lists games. action 1 (or any unknown action) filters by ven_code when given, else returns
// all; action 2 looks one game up by ven_game_key.
func (r *Reader) GetGame(ctx context.Context, req *pb.GetGameRequest) *pb.GetGameResponse {
	fail := func(code int64, msg string) *pb.GetGameResponse { return &pb.GetGameResponse{Code: code, Msg: msg} }
	if req == nil {
		return fail(paramErr, "request must not be empty")
	}
	var (
		rows []row
		err  error
	)
	switch {
	case req.Action == 2:
		if req.VenGameKey == "" {
			return fail(paramErr, "ven_game_key must not be empty when action is 2")
		}
		rows, err = r.all(ctx, "t_game", bowide.Game.Cols, entsql.EQ("ven_key", req.VenGameKey))
		if err == nil {
			if len(rows) == 0 {
				return fail(notFound, fmt.Sprintf("no game found for ven_game_key %s", req.VenGameKey))
			}
			rows = rows[:1] // the legacy lookup returned the first match
		}
	case req.VenCode != "":
		if !allowedVenCodes[req.VenCode] {
			return fail(paramErr, fmt.Sprintf("unsupported vendor code: %s, supported: ORANGE, LUCKOAI, GL, BETBY, DBLIVE", req.VenCode))
		}
		rows, err = r.all(ctx, "t_game", bowide.Game.Cols, entsql.EQ("code", req.VenCode))
	default:
		rows, err = r.all(ctx, "t_game", bowide.Game.Cols)
	}
	if err != nil {
		return fail(internal, "database query failed: "+err.Error())
	}
	list := make([]*pb.GameInfo, 0, len(rows))
	for _, g := range rows {
		list = append(list, &pb.GameInfo{
			Id: i64(g, "id"), VenId: i64(g, "ven_id"), CatId: i64(g, "cat_id"), GroupId: i64(g, "group_id"),
			ChanId: i64(g, "chan_id"), LoadType: u32(g, "load_type"), VenKey: str(g, "ven_key"),
			Code: str(g, "ven_game_cat"), // legacy: the proto's "code" is the vendor's game category
			Name: str(g, "ven_name"), Image: str(g, "image"),
		})
	}
	return &pb.GetGameResponse{Code: ok, Msg: "success", GameList: list}
}

// GetGameDeleted lists archived games, optionally filtered by ven_code and/or ven_game_key.
func (r *Reader) GetGameDeleted(ctx context.Context, req *pb.GetGameRequest) *pb.GetGameDeletedResponse {
	var conds []*entsql.Predicate
	if req != nil && req.VenCode != "" {
		conds = append(conds, entsql.EQ("code", req.VenCode))
	}
	if req != nil && req.VenGameKey != "" {
		conds = append(conds, entsql.EQ("ven_key", req.VenGameKey))
	}
	rows, err := r.all(ctx, "t_game_deleted", bowide.Game.ArchivedCols(), conds...)
	if err != nil {
		return &pb.GetGameDeletedResponse{Code: internal, Msg: err.Error()}
	}
	list := make([]*pb.GameDeletedInfo, 0, len(rows))
	for _, g := range rows {
		list = append(list, &pb.GameDeletedInfo{
			Id: i64(g, "id"), VenId: i64(g, "ven_id"), CatId: i64(g, "cat_id"), GroupId: i64(g, "group_id"),
			ChanId: i64(g, "chan_id"), LoadType: u32(g, "load_type"), VenKey: str(g, "ven_key"),
			Code: str(g, "ven_game_cat"), Name: str(g, "ven_name"), Image: str(g, "image"),
			DeleteUtype: u32(g, "delete_utype"), DeleteUid: i64(g, "delete_uid"), DeleteNotes: str(g, "delete_notes"), DeleteAt: i64(g, "delete_at"),
		})
	}
	return &pb.GetGameDeletedResponse{Code: ok, Msg: "success", GameList: list}
}

// ---- categories ----

// GetGameCategory lists categories. Legacy quirk kept: status and channel are always sent as 1,
// whatever the table holds, to stay in step with the values the platform uses.
func (r *Reader) GetGameCategory(ctx context.Context, _ *pb.Empty) *pb.GetGameCategoryResponse {
	rows, err := r.all(ctx, "t_game_category", bowide.Category.Cols)
	if err != nil {
		return &pb.GetGameCategoryResponse{Code: internal, Msg: err.Error()}
	}
	list := make([]*pb.GameCategoryInfo, 0, len(rows))
	for _, c := range rows {
		list = append(list, &pb.GameCategoryInfo{
			Id: i64(c, "id"), Code: str(c, "code"), Name: str(c, "name"), Names: nameEntries(c["names"]), Weight: i64(c, "weight"),
			Status: 1, Channel: 1,
			UpdateUtype: u32(c, "update_utype"), UpdateUid: i64(c, "update_uid"), Updates: i64(c, "updates"), UpdateAt: i64(c, "update_at"),
			CreateUtype: u32(c, "create_utype"), CreateUid: i64(c, "create_uid"), CreateAt: i64(c, "create_at"),
		})
	}
	return &pb.GetGameCategoryResponse{Code: ok, Msg: "success", CategoryList: list}
}

func (r *Reader) GetGameCategoryDeleted(ctx context.Context, _ *pb.Empty) *pb.GetGameCategoryDeletedResponse {
	rows, err := r.all(ctx, "t_game_category_deleted", bowide.Category.ArchivedCols())
	if err != nil {
		return &pb.GetGameCategoryDeletedResponse{Code: internal, Msg: err.Error()}
	}
	list := make([]*pb.GameCategoryDeletedInfo, 0, len(rows))
	for _, c := range rows {
		list = append(list, &pb.GameCategoryDeletedInfo{
			Id: i64(c, "id"), Code: str(c, "code"), Name: str(c, "name"), Names: nameEntries(c["names"]), Weight: i64(c, "weight"),
			Status: u32(c, "status"), Channel: u32(c, "channel"), // the archive keeps the real values
			UpdateUtype: u32(c, "update_utype"), UpdateUid: i64(c, "update_uid"), Updates: i64(c, "updates"), UpdateAt: i64(c, "update_at"),
			CreateUtype: u32(c, "create_utype"), CreateUid: i64(c, "create_uid"), CreateAt: i64(c, "create_at"),
			DeleteUtype: u32(c, "delete_utype"), DeleteUid: i64(c, "delete_uid"), DeleteNotes: str(c, "delete_notes"), DeleteAt: i64(c, "delete_at"),
		})
	}
	return &pb.GetGameCategoryDeletedResponse{Code: ok, Msg: "success", CategoryList: list}
}

// ---- groups ----

func groupInfo(g row) *pb.GameGroupInfo {
	return &pb.GameGroupInfo{
		Id: i64(g, "id"), CatId: i64(g, "cat_id"), VenId: i64(g, "ven_id"), Code: str(g, "code"), Name: str(g, "name"),
		Currencies: strList(g["currencies"]), LoadType: u32(g, "load_type"), Status: u32(g, "status"), Notes: str(g, "notes"),
		Extra: strMap(g["extra"]), GameCount: i64(g, "game_count"), Weight: i64(g, "weight"),
		UpdateUtype: u32(g, "update_utype"), UpdateUid: i64(g, "update_uid"), Updates: i64(g, "updates"), UpdateAt: i64(g, "update_at"),
		CreateUtype: u32(g, "create_utype"), CreateUid: i64(g, "create_uid"), CreateAt: i64(g, "create_at"),
	}
}

func (r *Reader) GetGameGroup(ctx context.Context, _ *pb.Empty) *pb.GetGameGroupResponse {
	rows, err := r.all(ctx, "t_game_group", bowide.Group.Cols)
	if err != nil {
		return &pb.GetGameGroupResponse{Code: internal, Msg: err.Error()}
	}
	list := make([]*pb.GameGroupInfo, 0, len(rows))
	for _, g := range rows {
		list = append(list, groupInfo(g))
	}
	return &pb.GetGameGroupResponse{Code: ok, Msg: "success", GroupList: list}
}

func (r *Reader) GetGameGroupDeleted(ctx context.Context, _ *pb.Empty) *pb.GetGameGroupDeletedResponse {
	rows, err := r.all(ctx, "t_game_group_deleted", bowide.Group.ArchivedCols())
	if err != nil {
		return &pb.GetGameGroupDeletedResponse{Code: internal, Msg: err.Error()}
	}
	list := make([]*pb.GameGroupDeletedInfo, 0, len(rows))
	for _, g := range rows {
		b := groupInfo(g)
		list = append(list, &pb.GameGroupDeletedInfo{
			Id: b.Id, CatId: b.CatId, VenId: b.VenId, Code: b.Code, Name: b.Name, Currencies: b.Currencies, LoadType: b.LoadType,
			Status: b.Status, Notes: b.Notes, Extra: b.Extra, GameCount: b.GameCount, Weight: b.Weight,
			UpdateUtype: b.UpdateUtype, UpdateUid: b.UpdateUid, Updates: b.Updates, UpdateAt: b.UpdateAt,
			CreateUtype: b.CreateUtype, CreateUid: b.CreateUid, CreateAt: b.CreateAt,
			DeleteUtype: u32(g, "delete_utype"), DeleteUid: i64(g, "delete_uid"), DeleteNotes: str(g, "delete_notes"), DeleteAt: i64(g, "delete_at"),
		})
	}
	return &pb.GetGameGroupDeletedResponse{Code: ok, Msg: "success", GroupList: list}
}

// ---- vendors ----

func (r *Reader) GetVendor(ctx context.Context, _ *pb.Empty) *pb.GetVendorResponse {
	rows, err := r.all(ctx, "t_vendor", bowide.Vendor.Cols)
	if err != nil {
		return &pb.GetVendorResponse{Code: internal, Msg: err.Error()}
	}
	list := make([]*pb.VendorInfo, 0, len(rows))
	for _, v := range rows {
		list = append(list, &pb.VendorInfo{
			Id: i64(v, "id"), ChanId: i64(v, "chan_id"), Code: str(v, "code"), Abbr: str(v, "abbr"), Name: str(v, "name"), Logo: str(v, "logo"),
			Status: u32(v, "status"), Notes: str(v, "notes"), Weight: i64(v, "weight"), Settings: strMap(v["settings"]), Extra: strMap(v["extra"]),
			UpdateUtype: u32(v, "update_utype"), UpdateUid: i64(v, "update_uid"), Updates: i64(v, "updates"), UpdateAt: i64(v, "update_at"),
			CreateUtype: u32(v, "create_utype"), CreateUid: i64(v, "create_uid"), CreateAt: i64(v, "create_at"),
		})
	}
	return &pb.GetVendorResponse{Code: ok, Msg: "success", VendorList: list}
}

func (r *Reader) GetVendorDeleted(ctx context.Context, _ *pb.Empty) *pb.GetVendorDeletedResponse {
	rows, err := r.all(ctx, "t_vendor_deleted", bowide.Vendor.ArchivedCols())
	if err != nil {
		return &pb.GetVendorDeletedResponse{Code: internal, Msg: err.Error()}
	}
	list := make([]*pb.VendorDeletedInfo, 0, len(rows))
	for _, v := range rows {
		list = append(list, &pb.VendorDeletedInfo{
			Id: i64(v, "id"), ChanId: i64(v, "chan_id"), Code: str(v, "code"), Abbr: str(v, "abbr"), Name: str(v, "name"), Logo: str(v, "logo"),
			Status: u32(v, "status"), Notes: str(v, "notes"), Weight: i64(v, "weight"), Settings: strMap(v["settings"]), Extra: strMap(v["extra"]),
			UpdateUtype: u32(v, "update_utype"), UpdateUid: i64(v, "update_uid"), Updates: i64(v, "updates"), UpdateAt: i64(v, "update_at"),
			CreateUtype: u32(v, "create_utype"), CreateUid: i64(v, "create_uid"), CreateAt: i64(v, "create_at"),
			DeleteUtype: u32(v, "delete_utype"), DeleteUid: i64(v, "delete_uid"), DeleteNotes: str(v, "delete_notes"), DeleteAt: i64(v, "delete_at"),
		})
	}
	return &pb.GetVendorDeletedResponse{Code: ok, Msg: "success", VendorList: list}
}

// ---- channels ----

func (r *Reader) GetChannel(ctx context.Context, _ *pb.Empty) *pb.GetChannelResponse {
	rows, err := r.all(ctx, "t_game_channel", bowide.Channel.Cols)
	if err != nil {
		return &pb.GetChannelResponse{Code: internal, Msg: err.Error()}
	}
	list := make([]*pb.GameChannelInfo, 0, len(rows))
	for _, c := range rows {
		list = append(list, &pb.GameChannelInfo{
			Id: i64(c, "id"), Code: str(c, "code"), Name: str(c, "name"), Currency: str(c, "currency"), LoadType: u32(c, "load_type"),
			Weight: i64(c, "weight"), Status: u32(c, "status"), Extra: strMap(c["extra"]),
			UpdateUtype: u32(c, "update_utype"), UpdateUid: i64(c, "update_uid"), Updates: i64(c, "updates"), UpdateAt: i64(c, "update_at"),
			CreateUtype: u32(c, "create_utype"), CreateUid: i64(c, "create_uid"), CreateAt: i64(c, "create_at"),
		})
	}
	return &pb.GetChannelResponse{Code: ok, Msg: "success", ChannelList: list}
}

func (r *Reader) GetChannelDeleted(ctx context.Context, _ *pb.Empty) *pb.GetChannelDeletedResponse {
	rows, err := r.all(ctx, "t_game_channel_deleted", bowide.Channel.ArchivedCols())
	if err != nil {
		return &pb.GetChannelDeletedResponse{Code: internal, Msg: err.Error()}
	}
	list := make([]*pb.GameChannelDeletedInfo, 0, len(rows))
	for _, c := range rows {
		list = append(list, &pb.GameChannelDeletedInfo{
			Id: i64(c, "id"), Code: str(c, "code"), Name: str(c, "name"), Currency: str(c, "currency"), LoadType: u32(c, "load_type"),
			Weight: i64(c, "weight"), Status: u32(c, "status"), Extra: strMap(c["extra"]),
			UpdateUtype: u32(c, "update_utype"), UpdateUid: i64(c, "update_uid"), Updates: i64(c, "updates"), UpdateAt: i64(c, "update_at"),
			CreateUtype: u32(c, "create_utype"), CreateUid: i64(c, "create_uid"), CreateAt: i64(c, "create_at"),
			DeleteUtype: u32(c, "delete_utype"), DeleteUid: i64(c, "delete_uid"), DeleteNotes: str(c, "delete_notes"), DeleteAt: i64(c, "delete_at"),
		})
	}
	return &pb.GetChannelDeletedResponse{Code: ok, Msg: "success", ChannelList: list}
}

// ---- vendor code mappings ----

// The three lookups need our currency, device and language codes, owned by another service. They fail until
// that is redesigned, so a caller cannot mistake it for "no mapping".
const noMapping = "vendor code mapping is not available yet"

func (r *Reader) GetVendorCurr(context.Context, *pb.GetVendorCurrRequest) *pb.GetVendorCurrResponse {
	return &pb.GetVendorCurrResponse{Code: internal, Msg: noMapping}
}

func (r *Reader) GetVendorDevice(context.Context, *pb.GetVendorDeviceRequest) *pb.GetVendorDeviceResponse {
	return &pb.GetVendorDeviceResponse{Code: internal, Msg: noMapping}
}

func (r *Reader) GetVendorLang(context.Context, *pb.GetVendorLangRequest) *pb.GetVendorLangResponse {
	return &pb.GetVendorLangResponse{Code: internal, Msg: noMapping}
}

var mappingDeletedCols = func(venCol, idCol string) []bowide.Col {
	return []bowide.Col{{Name: "ven_code", Kind: bowide.Str}, {Name: venCol, Kind: bowide.Str}, {Name: idCol, Kind: bowide.Str},
		{Name: "createAt", Kind: bowide.Int}, {Name: "updateAt", Kind: bowide.Int}, {Name: "delete_notes", Kind: bowide.Str}, {Name: "delete_at", Kind: bowide.Int}}
}

// GetVendorCodeDeleted lists archived vendor mappings of all three kinds (currency, device, language),
// optionally for one vendor. Each is reported as {type, param_code (the vendor's code), type_code (our id)}.
func (r *Reader) GetVendorCodeDeleted(ctx context.Context, req *pb.GetVendorCodeRequest) *pb.GetVendorCodeDeletedResponse {
	var where []*entsql.Predicate
	if req != nil && req.VenCode != "" {
		where = append(where, entsql.EQ("ven_code", req.VenCode))
	}
	var list []*pb.VendorCodeDeletedInfo
	for _, k := range []struct{ typ, table, venCol, idCol string }{
		{"curr", "t_vendor_curr_deleted", "ven_curr", "curr_id"},
		{"device", "t_vendor_device_deleted", "ven_device", "device_id"},
		{"lang", "t_vendor_lang_deleted", "ven_lang", "lang_id"},
	} {
		rows, err := r.all(ctx, k.table, mappingDeletedCols(k.venCol, k.idCol), where...)
		if err != nil {
			return &pb.GetVendorCodeDeletedResponse{Code: internal, Msg: err.Error()}
		}
		for _, m := range rows {
			list = append(list, &pb.VendorCodeDeletedInfo{
				Id: i64(m, "id"), VenCode: str(m, "ven_code"), Type: k.typ, ParamCode: str(m, k.venCol), TypeCode: str(m, k.idCol),
				CreateAt: i64(m, "createAt"), UpdateAt: i64(m, "updateAt"), DeleteNotes: str(m, "delete_notes"), DeleteAt: i64(m, "delete_at"),
			})
		}
	}
	return &pb.GetVendorCodeDeletedResponse{Code: ok, Msg: "success", VendorCodeList: list}
}
