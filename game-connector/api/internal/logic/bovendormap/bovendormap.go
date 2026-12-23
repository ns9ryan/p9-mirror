// Package bovendormap is the back-office CRUD for the three vendor mapping tables, which differ only
// in names: vendor currency (t_vendor_curr), device (t_vendor_device) and language (t_vendor_lang).
// Each row says "this vendor calls our <currency|device|language> X by this code".
//
// One implementation serves all three, driven by a Spec. It builds its queries with ent's SQL builder rather
// than using three typed entities, since the tables share one shape.
package bovendormap

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"oa.98ent.com/p9/game-connector/pkg/bo"
	"oa.98ent.com/p9/game-connector/pkg/infra/db"

	entsql "entgo.io/ent/dialect/sql"

	"github.com/zeromicro/go-zero/core/logx"
)

// Spec names the table and columns of one mapping.
type Spec struct {
	Kind     string // "VendorCurr": used in error messages, as the legacy code did
	Noun     string // "vendor curr": used in the not-found message
	Table    string // main table
	Deleted  string // archive table that deletes are copied into (read by the hq-bo sync)
	VenCol   string // the vendor's own code, e.g. ven_curr
	IDCol    string // our id for it, e.g. curr_id
	VenField string // legacy Go field names, used only to word error text identically
	IDField  string
}

var (
	Curr = Spec{Kind: "VendorCurr", Noun: "vendor curr", Table: "t_vendor_curr", Deleted: "t_vendor_curr_deleted",
		VenCol: "ven_curr", IDCol: "curr_id", VenField: "VenCurr", IDField: "CurrId"}
	Device = Spec{Kind: "VendorDevice", Noun: "vendor device", Table: "t_vendor_device", Deleted: "t_vendor_device_deleted",
		VenCol: "ven_device", IDCol: "device_id", VenField: "VenDevice", IDField: "DeviceId"}
	Lang = Spec{Kind: "VendorLang", Noun: "vendor lang", Table: "t_vendor_lang", Deleted: "t_vendor_lang_deleted",
		VenCol: "ven_lang", IDCol: "lang_id", VenField: "VenLang", IDField: "LangId"}
)

// Item is one mapping row as sent by the client. Fields left empty on an update are not changed.
type Item struct {
	Id      int64
	VenCode string
	Ven     string // the vendor's code (ven_curr / ven_device / ven_lang)
	ID      string // our id (curr_id / device_id / lang_id)
}

// Service runs the operations of one mapping.
type Service struct {
	spec Spec
	db   *db.Vendor
	now  func() time.Time
}

func New(spec Spec, v *db.Vendor) *Service {
	return &Service{spec: spec, db: v, now: time.Now}
}

// legacy renders an item the way the legacy code printed it ("%+v" of its model struct),
// so error text stays the same for clients that show it.
func (s *Service) legacy(it Item) string {
	return fmt.Sprintf("{Id:%d VenCode:%s %s:%s %s:%s CreateAt:0 UpdateAt:0}", it.Id, it.VenCode, s.spec.VenField, it.Ven, s.spec.IDField, it.ID)
}

// Create adds mappings. Every item is tried; the failures are reported together at the end.
// The duplicate check is on (our id, vendor code) alone, without the vendor: the legacy rule.
func (s *Service) Create(ctx context.Context, items []Item) error {
	if len(items) == 0 {
		return fmt.Errorf("Create%ss param empty", s.spec.Kind)
	}
	var errs []string
	for _, it := range items {
		if it.VenCode == "" || it.ID == "" || it.Ven == "" {
			errs = append(errs, fmt.Sprintf("invalid item %s", s.legacy(it)))
			continue
		}
		n, err := db.Count(ctx, s.db, s.db.SQL().Select(entsql.Count("*")).From(entsql.Table(s.spec.Table)).
			Where(entsql.And(entsql.EQ(s.spec.IDCol, it.ID), entsql.EQ(s.spec.VenCol, it.Ven))))
		if err != nil {
			errs = append(errs, fmt.Sprintf("db error for %s: %v", s.legacy(it), err))
			continue
		}
		if n > 0 {
			errs = append(errs, fmt.Sprintf("already exists: %s", s.legacy(it)))
			continue
		}
		ins, args := s.db.SQL().Insert(s.spec.Table).Columns("ven_code", s.spec.VenCol, s.spec.IDCol, "createAt", "updateAt").
			Values(it.VenCode, it.Ven, it.ID, s.now().UnixMilli(), 0).Query()
		if _, err := s.db.ExecContext(ctx, ins, args...); err != nil {
			errs = append(errs, fmt.Sprintf("create error for %s: %v", s.legacy(it), err))
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("errors occurred: %v", errs)
	}
	return nil
}

// Update changes the non-empty fields of the row with it.Id.
func (s *Service) Update(ctx context.Context, it Item) error {
	if it.Id == 0 {
		return fmt.Errorf("id or code params invalid")
	}
	upd := s.db.SQL().Update(s.spec.Table).Set("updateAt", s.now().UnixMilli())
	if it.VenCode != "" {
		upd.Set("ven_code", it.VenCode)
	}
	if it.Ven != "" {
		upd.Set(s.spec.VenCol, it.Ven)
	}
	if it.ID != "" {
		upd.Set(s.spec.IDCol, it.ID)
	}
	q, args := upd.Where(entsql.EQ("id", it.Id)).Query()
	res, err := s.db.ExecContext(ctx, q, args...)
	if err != nil {
		return fmt.Errorf("update %s: %w", s.spec.Kind, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("no rows updated")
	}
	return nil
}

type row struct {
	Id                  int64
	VenCode, Ven, RefID sql.NullString
	CreateAt, UpdateAt  sql.NullInt64 // NULL in some real rows; reads as 0 in lists, archived as it was
}

func (s *Service) selectRows() *entsql.Selector {
	return s.db.SQL().Select("id", "ven_code", s.spec.VenCol, s.spec.IDCol, "createAt", "updateAt").From(entsql.Table(s.spec.Table))
}

// rows runs a selector made by selectRows.
func (s *Service) rows(ctx context.Context, sel *entsql.Selector) ([]row, error) {
	q, args := sel.Query()
	res, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer res.Close()
	var out []row
	for res.Next() {
		var r row
		if err := res.Scan(&r.Id, &r.VenCode, &r.Ven, &r.RefID, &r.CreateAt, &r.UpdateAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, res.Err()
}

// Delete removes mappings by id. Each one is copied into the archive table first, in the same
// transaction as the delete, so there is never an archive row without a delete or the reverse.
// One failing id does not stop the others.
func (s *Service) Delete(ctx context.Context, ids []int64) error {
	if len(ids) == 0 {
		return fmt.Errorf("Delete%s param invalid", s.spec.Kind)
	}
	var failedIDs []string
	seen := map[int64]bool{}
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		if err := s.deleteOne(ctx, id); err != nil {
			failedIDs = append(failedIDs, fmt.Sprintf("%d: %v", id, err))
		}
	}
	if len(failedIDs) > 0 {
		return fmt.Errorf("Delete%s failed for id [%s]", s.spec.Kind, strings.Join(failedIDs, "; "))
	}
	return nil
}

func (s *Service) deleteOne(ctx context.Context, id int64) error {
	if id < 1 {
		return fmt.Errorf("param invalid")
	}
	found, err := s.rows(ctx, s.selectRows().Where(entsql.EQ("id", id)).Limit(1))
	if err != nil {
		return fmt.Errorf("Get%sById|%v", s.spec.Kind, err)
	}
	if len(found) == 0 {
		return fmt.Errorf("%s not found", s.spec.Noun)
	}
	if err := s.archive(ctx, found[0]); err != nil {
		logx.WithContext(ctx).Errorf("Delete%s id=%d: %v", s.spec.Kind, id, err)
		return fmt.Errorf("Delete%s %v", s.spec.Kind, err)
	}
	return nil
}

// archive copies the row into the archive table and removes it, in one transaction.
func (s *Service) archive(ctx context.Context, r row) error {
	tx, err := s.db.Tx(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }() // no effect after Commit
	q, args := s.db.SQL().Insert(s.spec.Deleted).
		Columns("id", "ven_code", s.spec.VenCol, s.spec.IDCol, "createAt", "updateAt", "delete_notes", "delete_at").
		Values(r.Id, r.VenCode, r.Ven, r.RefID, r.CreateAt, r.UpdateAt, "", s.now().Unix()).Query()
	if _, err := tx.ExecContext(ctx, q, args...); err != nil {
		return fmt.Errorf("archive fail: %w", err)
	}
	q, args = s.db.SQL().Delete(s.spec.Table).Where(entsql.EQ("id", r.Id)).Query()
	res, err := tx.ExecContext(ctx, q, args...)
	if err != nil {
		return fmt.Errorf("delete fail: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("delete fail: no rows affected")
	}
	return tx.Commit()
}

// List returns one page, newest first. Item keys are the legacy ones, including the unusual "CreateAt" and
// "UpdateAt". "name" is empty: it came from another service's tables (pending the currency/language/device redesign).
func (s *Service) List(ctx context.Context, index, size int64) (*bo.Listing, error) {
	page, limit, offset := bo.Page(index, size)
	total, err := db.Count(ctx, s.db, s.db.SQL().Select(entsql.Count("*")).From(entsql.Table(s.spec.Table)))
	if err != nil {
		return nil, fmt.Errorf("Get%sList count fail: %v", s.spec.Kind, err)
	}
	rows, err := s.rows(ctx, s.selectRows().OrderBy(entsql.Desc("id")).Limit(int(limit)).Offset(int(offset)))
	if err != nil {
		return nil, fmt.Errorf("Get%sList query fail: %v", s.spec.Kind, err)
	}
	items := make([]map[string]any, 0, len(rows))
	for _, r := range rows {
		items = append(items, map[string]any{
			"id": r.Id, "ven_code": r.VenCode.String, s.spec.VenCol: r.Ven.String, s.spec.IDCol: r.RefID.String,
			"CreateAt": r.CreateAt.Int64, "UpdateAt": r.UpdateAt.Int64, "name": "",
		})
	}
	return &bo.Listing{List: items, Count: total, Page: page}, nil
}
