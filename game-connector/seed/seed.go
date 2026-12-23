// Package seed is the data a new database starts with: the game catalog and the vendor code mappings, written
// as Go values and inserted through ent.
//
// Not in it, on purpose: t_vendor_config (vendor API credentials) and t_user (the admin login), the per-player
// tables (t_vendor_member, t_softswiss_extra) and t_game_order_track (order history).
//
// Run it with `go run ./cmd/migrate -seed`. To change the data, edit the data_*.go files.
package seed

import (
	"context"
	"fmt"
	"log"

	"oa.98ent.com/p9/game-connector/ent/vendordb"
	"oa.98ent.com/p9/game-connector/pkg/infra/db"

	"entgo.io/ent/dialect"
)

// batch is rows per INSERT. PostgreSQL allows 65535 parameters; the widest table has 23 columns.
const batch = 500

var tables = []struct {
	name string
	seed func(context.Context, *vendordb.Client) (int, error)
}{
	{"t_game_category", seedGameCategory},
	{"t_game_category_deleted", seedGameCategoryDeleted},
	{"t_game_channel", seedGameChannel},
	{"t_game_group", seedGameGroup},
	{"t_game_group_deleted", seedGameGroupDeleted},
	{"t_game", seedGame},
	{"t_vendor", seedVendor},
	{"t_vendor_curr", seedVendorCurr},
	{"t_vendor_device", seedVendorDevice},
	{"t_vendor_lang", seedVendorLang},
}

// Seed inserts every seed row whose id is not in the database yet, in one transaction, and returns how many it
// inserted. A row that is already there is left alone, so running it again never overwrites later changes.
func Seed(ctx context.Context, v *db.Vendor) (int, error) {
	tx, err := v.Tx(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback() // no-op after Commit

	total := 0
	for _, t := range tables {
		n, err := t.seed(ctx, tx.Client())
		if err != nil {
			return 0, fmt.Errorf("seed %s: %w", t.name, err)
		}
		// The ids were given, so the identity sequence has not moved: next id = max(id)+1.
		if v.Dialect == dialect.Postgres {
			q := fmt.Sprintf(`SELECT setval(pg_get_serial_sequence('%s', 'id'), COALESCE(MAX(id), 0) + 1, false) FROM "%s"`, t.name, t.name)
			if _, err := tx.ExecContext(ctx, q); err != nil {
				return 0, fmt.Errorf("sequence %s: %w", t.name, err)
			}
		}
		log.Printf("seed %-24s inserted %6d", t.name, n)
		total += n
	}
	return total, tx.Commit()
}

// insertMissing creates, in batches, the rows whose id the table does not have.
func insertMissing[R, C any](ctx context.Context, rows []R, id func(R) int64, existing func(context.Context) ([]int64, error),
	build func(R) C, save func(context.Context, []C) error) (int, error) {
	ids, err := existing(ctx)
	if err != nil {
		return 0, err
	}
	have := make(map[int64]bool, len(ids))
	for _, i := range ids {
		have[i] = true
	}
	var missing []C
	for _, r := range rows {
		if !have[id(r)] {
			missing = append(missing, build(r))
		}
	}
	for i := 0; i < len(missing); i += batch {
		if err := save(ctx, missing[i:min(i+batch, len(missing))]); err != nil {
			return 0, err
		}
	}
	return len(missing), nil
}

func seedGameCategory(ctx context.Context, c *vendordb.Client) (int, error) {
	return insertMissing(ctx, gameCategoryRows, func(r *vendordb.GameCategory) int64 { return r.ID }, c.GameCategory.Query().IDs,
		func(r *vendordb.GameCategory) *vendordb.GameCategoryCreate {
			return c.GameCategory.Create().
				SetID(r.ID).
				SetCode(r.Code).
				SetName(r.Name).
				SetNames(r.Names).
				SetWeight(r.Weight).
				SetStatus(r.Status).
				SetChannel(r.Channel).
				SetUpdateUtype(r.UpdateUtype).
				SetUpdateUID(r.UpdateUID).
				SetUpdates(r.Updates).
				SetUpdateAt(r.UpdateAt).
				SetCreateUtype(r.CreateUtype).
				SetCreateUID(r.CreateUID).
				SetCreateAt(r.CreateAt)
		},
		func(ctx context.Context, b []*vendordb.GameCategoryCreate) error {
			return c.GameCategory.CreateBulk(b...).Exec(ctx)
		})
}

func seedGameCategoryDeleted(ctx context.Context, c *vendordb.Client) (int, error) {
	return insertMissing(ctx, gameCategoryDeletedRows, func(r *vendordb.GameCategoryDeleted) int64 { return r.ID }, c.GameCategoryDeleted.Query().IDs,
		func(r *vendordb.GameCategoryDeleted) *vendordb.GameCategoryDeletedCreate {
			return c.GameCategoryDeleted.Create().
				SetID(r.ID).
				SetCode(r.Code).
				SetName(r.Name).
				SetNames(r.Names).
				SetWeight(r.Weight).
				SetStatus(r.Status).
				SetChannel(r.Channel).
				SetUpdateUtype(r.UpdateUtype).
				SetUpdateUID(r.UpdateUID).
				SetUpdates(r.Updates).
				SetUpdateAt(r.UpdateAt).
				SetCreateUtype(r.CreateUtype).
				SetCreateUID(r.CreateUID).
				SetCreateAt(r.CreateAt).
				SetDeleteUtype(r.DeleteUtype).
				SetDeleteUID(r.DeleteUID).
				SetDeleteNotes(r.DeleteNotes).
				SetDeleteAt(r.DeleteAt)
		},
		func(ctx context.Context, b []*vendordb.GameCategoryDeletedCreate) error {
			return c.GameCategoryDeleted.CreateBulk(b...).Exec(ctx)
		})
}

func seedGameChannel(ctx context.Context, c *vendordb.Client) (int, error) {
	return insertMissing(ctx, gameChannelRows, func(r *vendordb.GameChannel) int64 { return r.ID }, c.GameChannel.Query().IDs,
		func(r *vendordb.GameChannel) *vendordb.GameChannelCreate {
			return c.GameChannel.Create().
				SetID(r.ID).
				SetCode(r.Code).
				SetName(r.Name).
				SetCurrency(r.Currency).
				SetWeight(r.Weight).
				SetStatus(r.Status).
				SetExtra(r.Extra).
				SetLoadType(r.LoadType).
				SetUpdateUtype(r.UpdateUtype).
				SetUpdateUID(r.UpdateUID).
				SetUpdates(r.Updates).
				SetUpdateAt(r.UpdateAt).
				SetCreateUtype(r.CreateUtype).
				SetCreateUID(r.CreateUID).
				SetCreateAt(r.CreateAt)
		},
		func(ctx context.Context, b []*vendordb.GameChannelCreate) error {
			return c.GameChannel.CreateBulk(b...).Exec(ctx)
		})
}

func seedGameGroup(ctx context.Context, c *vendordb.Client) (int, error) {
	return insertMissing(ctx, gameGroupRows, func(r *vendordb.GameGroup) int64 { return r.ID }, c.GameGroup.Query().IDs,
		func(r *vendordb.GameGroup) *vendordb.GameGroupCreate {
			return c.GameGroup.Create().
				SetID(r.ID).
				SetCatID(r.CatID).
				SetVenID(r.VenID).
				SetCode(r.Code).
				SetName(r.Name).
				SetCurrencies(r.Currencies).
				SetLoadType(r.LoadType).
				SetStatus(r.Status).
				SetNotes(r.Notes).
				SetExtra(r.Extra).
				SetGameCount(r.GameCount).
				SetWeight(r.Weight).
				SetUpdateUtype(r.UpdateUtype).
				SetUpdateUID(r.UpdateUID).
				SetUpdates(r.Updates).
				SetUpdateAt(r.UpdateAt).
				SetCreateUtype(r.CreateUtype).
				SetCreateUID(r.CreateUID).
				SetCreateAt(r.CreateAt)
		},
		func(ctx context.Context, b []*vendordb.GameGroupCreate) error {
			return c.GameGroup.CreateBulk(b...).Exec(ctx)
		})
}

func seedGameGroupDeleted(ctx context.Context, c *vendordb.Client) (int, error) {
	return insertMissing(ctx, gameGroupDeletedRows, func(r *vendordb.GameGroupDeleted) int64 { return r.ID }, c.GameGroupDeleted.Query().IDs,
		func(r *vendordb.GameGroupDeleted) *vendordb.GameGroupDeletedCreate {
			return c.GameGroupDeleted.Create().
				SetID(r.ID).
				SetCatID(r.CatID).
				SetVenID(r.VenID).
				SetCode(r.Code).
				SetName(r.Name).
				SetCurrencies(r.Currencies).
				SetLoadType(r.LoadType).
				SetStatus(r.Status).
				SetNotes(r.Notes).
				SetExtra(r.Extra).
				SetGameCount(r.GameCount).
				SetWeight(r.Weight).
				SetUpdateUtype(r.UpdateUtype).
				SetUpdateUID(r.UpdateUID).
				SetUpdates(r.Updates).
				SetUpdateAt(r.UpdateAt).
				SetCreateUtype(r.CreateUtype).
				SetCreateUID(r.CreateUID).
				SetCreateAt(r.CreateAt).
				SetDeleteUtype(r.DeleteUtype).
				SetDeleteUID(r.DeleteUID).
				SetDeleteNotes(r.DeleteNotes).
				SetDeleteAt(r.DeleteAt)
		},
		func(ctx context.Context, b []*vendordb.GameGroupDeletedCreate) error {
			return c.GameGroupDeleted.CreateBulk(b...).Exec(ctx)
		})
}

func seedGame(ctx context.Context, c *vendordb.Client) (int, error) {
	return insertMissing(ctx, gameRows, func(r *vendordb.Game) int64 { return r.ID }, c.Game.Query().IDs,
		func(r *vendordb.Game) *vendordb.GameCreate {
			return c.Game.Create().
				SetID(r.ID).
				SetCatID(r.CatID).
				SetGroupID(r.GroupID).
				SetVenID(r.VenID).
				SetCode(r.Code).
				SetName(r.Name).
				SetImage(r.Image).
				SetCurrencies(r.Currencies).
				SetStatus(r.Status).
				SetVenProps(r.VenProps).
				SetVenName(r.VenName).
				SetVenKey(r.VenKey).
				SetVenGameCat(r.VenGameCat).
				SetVenGameID(r.VenGameID).
				SetExtra(r.Extra).
				SetCreateAt(r.CreateAt).
				SetUpdateAt(r.UpdateAt).
				SetChanID(r.ChanID).
				SetLoadType(r.LoadType)
		},
		func(ctx context.Context, b []*vendordb.GameCreate) error { return c.Game.CreateBulk(b...).Exec(ctx) })
}

func seedVendor(ctx context.Context, c *vendordb.Client) (int, error) {
	return insertMissing(ctx, vendorRows, func(r *vendordb.Vendor) int64 { return r.ID }, c.Vendor.Query().IDs,
		func(r *vendordb.Vendor) *vendordb.VendorCreate {
			return c.Vendor.Create().
				SetID(r.ID).
				SetCode(r.Code).
				SetAbbr(r.Abbr).
				SetName(r.Name).
				SetStatus(r.Status).
				SetNotes(r.Notes).
				SetWeight(r.Weight).
				SetSettings(r.Settings).
				SetExtra(r.Extra).
				SetIps(r.Ips).
				SetChanID(r.ChanID).
				SetUpdateUtype(r.UpdateUtype).
				SetUpdateUID(r.UpdateUID).
				SetUpdates(r.Updates).
				SetUpdateAt(r.UpdateAt).
				SetCreateUtype(r.CreateUtype).
				SetCreateUID(r.CreateUID).
				SetCreateAt(r.CreateAt)
		},
		func(ctx context.Context, b []*vendordb.VendorCreate) error {
			return c.Vendor.CreateBulk(b...).Exec(ctx)
		})
}

func seedVendorCurr(ctx context.Context, c *vendordb.Client) (int, error) {
	return insertMissing(ctx, vendorCurrRows, func(r *vendordb.VendorCurr) int64 { return r.ID }, c.VendorCurr.Query().IDs,
		func(r *vendordb.VendorCurr) *vendordb.VendorCurrCreate {
			return c.VendorCurr.Create().
				SetID(r.ID).
				SetVenCode(r.VenCode).
				SetNillableCreateAt(r.CreateAt).
				SetNillableUpdateAt(r.UpdateAt).
				SetVenCurr(r.VenCurr).
				SetCurrID(r.CurrID)
		},
		func(ctx context.Context, b []*vendordb.VendorCurrCreate) error {
			return c.VendorCurr.CreateBulk(b...).Exec(ctx)
		})
}

func seedVendorDevice(ctx context.Context, c *vendordb.Client) (int, error) {
	return insertMissing(ctx, vendorDeviceRows, func(r *vendordb.VendorDevice) int64 { return r.ID }, c.VendorDevice.Query().IDs,
		func(r *vendordb.VendorDevice) *vendordb.VendorDeviceCreate {
			return c.VendorDevice.Create().
				SetID(r.ID).
				SetVenCode(r.VenCode).
				SetNillableCreateAt(r.CreateAt).
				SetNillableUpdateAt(r.UpdateAt).
				SetVenDevice(r.VenDevice).
				SetDeviceID(r.DeviceID)
		},
		func(ctx context.Context, b []*vendordb.VendorDeviceCreate) error {
			return c.VendorDevice.CreateBulk(b...).Exec(ctx)
		})
}

func seedVendorLang(ctx context.Context, c *vendordb.Client) (int, error) {
	return insertMissing(ctx, vendorLangRows, func(r *vendordb.VendorLang) int64 { return r.ID }, c.VendorLang.Query().IDs,
		func(r *vendordb.VendorLang) *vendordb.VendorLangCreate {
			return c.VendorLang.Create().
				SetID(r.ID).
				SetVenCode(r.VenCode).
				SetNillableCreateAt(r.CreateAt).
				SetNillableUpdateAt(r.UpdateAt).
				SetVenLang(r.VenLang).
				SetLangID(r.LangID)
		},
		func(ctx context.Context, b []*vendordb.VendorLangCreate) error {
			return c.VendorLang.CreateBulk(b...).Exec(ctx)
		})
}
