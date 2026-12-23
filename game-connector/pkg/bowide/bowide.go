// Package bowide is the back-office CRUD for the wide "catalog" tables that share one lifecycle:
// game category, game group, game channel and vendor. Each has an id, a few business columns, JSON
// columns, and creator/updater tracking; deleting archives the row into a *_deleted twin that the
// hq-bo sync reads.
//
// What differs per table (required fields, duplicate rule, which fields create keeps, server-side
// stamping, hooks) is declared in a Spec (specs.go); the lifecycle is written once here. Behavior
// is the legacy gateway's, including its quirks, which the Spec fields name.
package bowide

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"oa.98ent.com/p9/game-connector/ent/vendordb"
	"oa.98ent.com/p9/game-connector/pkg/bo"
	"oa.98ent.com/p9/game-connector/pkg/infra/db"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"

	"github.com/zeromicro/go-zero/core/logx"
)

type Kind int

const (
	Int Kind = iota
	Str
	JSON // stored as JSON text
)

type Col struct {
	Name string
	Kind Kind
}

// Dup is the duplicate rule checked on create: refuse when Col already equals the request field.
type Dup struct {
	Col   string                    // column to look in
	Field string                    // request field that supplies the value (not always the same name: see Category)
	Msg   func(value string) string // error text
}

// Spec describes one table.
type Spec struct {
	Name    string // used in error text: "GameCategory" -> "CreateGameCategory...", "DeleteGameCategory ..."
	Noun    string // "game category": the not-found message
	Table   string
	Deleted string // archive table; same columns as Table plus delete_utype/uid/notes/at
	Cols    []Col  // every column except id, in table order

	// create
	CreateInvalid string              // error text when Check fails
	Check         func(p Params) bool // required fields present
	Keep          []string            // request fields create stores; every other column gets its zero value
	StatusFromReq bool                // true: use the request status when non-zero, else 1; false: always 1
	KeepID        bool                // true: a non-zero request id is stored (0 = auto-increment)
	Dup           *Dup

	// update
	ByCode      bool // locate by code when no id is given
	RenameCheck bool // when id and code are both given, the new code must not belong to another row
	RenameMsg   func(code string) string
	ServerStamp bool // update_at is set by the server, and client values for create_* and updates are ignored

	// delete
	NotFound       string // not-found message; empty = "<Noun> not found"
	DeleteAtMillis bool   // legacy quirk: only channel stamps delete_at in milliseconds, the rest in seconds
	// BeforeDelete may refuse a delete (e.g. the row is still referenced).
	BeforeDelete func(ctx context.Context, d *db.Vendor, id int64) error
}

// Params is a request body's "param" object, decoded loosely so "was this field sent with a real
// value" can be answered the way GORM's struct update does: zero values mean "not sent".
type Params map[string]any

// ToParams converts a request struct (any value that marshals to a JSON object) into Params.
func ToParams(v any) (Params, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	p := Params{}
	if err := dec.Decode(&p); err != nil {
		return nil, err
	}
	return p, nil
}

// isZero follows reflect's rule that GORM uses: nil, 0, "" and false are zero; an empty but
// non-nil list or object is a real value.
func isZero(v any) bool {
	switch t := v.(type) {
	case nil:
		return true
	case string:
		return t == ""
	case bool:
		return !t
	case json.Number:
		f, err := t.Float64()
		return err == nil && f == 0
	}
	return false
}

func (p Params) int64(k string) int64 {
	switch t := p[k].(type) {
	case int:
		return int64(t)
	case int64:
		return t
	case int32:
		return int64(t)
	case uint8:
		return int64(t)
	case float64:
		return int64(t)
	case json.Number:
		if i, err := t.Int64(); err == nil {
			return i
		}
		f, _ := t.Float64()
		return int64(f)
	case string:
		i, _ := strconv.ParseInt(t, 10, 64)
		return i
	}
	return 0
}

func (p Params) str(k string) string {
	switch t := p[k].(type) {
	case string:
		return t
	case json.Number:
		return t.String()
	}
	return ""
}

// Str / Int are for Spec.Check functions.
func (p Params) Str(k string) string { return p.str(k) }
func (p Params) Int(k string) int64  { return p.int64(k) }

// value converts a request value to what the column stores.
func (c Col) value(v any) any {
	switch c.Kind {
	case Int:
		return Params{"v": v}.int64("v")
	case Str:
		return Params{"v": v}.str("v")
	default:
		b, _ := json.Marshal(v)
		return string(b) // a nil value is stored as the JSON text "null", as GORM's json serializer did
	}
}

func (c Col) zero() any { return c.value(nil) }

// Service runs a Spec on a connection.
type Service struct {
	spec Spec
	db   *db.Vendor
	now  func() time.Time
	// OnUpdated runs after a successful update with the changed row's id (e.g. to clear a cache).
	OnUpdated func(ctx context.Context, id int64)
}

func New(spec Spec, db *db.Vendor) *Service { return &Service{spec: spec, db: db, now: time.Now} }

// SetClock replaces the time source (tests, or a caller that must share one clock).
func (s *Service) SetClock(now func() time.Time) { s.now = now }

func colNames(cols []Col) []string {
	out := make([]string, len(cols))
	for i, c := range cols {
		out[i] = c.Name
	}
	return out
}

// count is the number of rows of table where col equals v.
func (s *Service) count(ctx context.Context, table, col string, v any) (int64, error) {
	return db.Count(ctx, s.db, s.db.SQL().Select(entsql.Count("*")).From(entsql.Table(table)).Where(entsql.EQ(col, v)))
}

// idByCode is the id of the row with the code, or 0.
func (s *Service) idByCode(ctx context.Context, code string) (int64, error) {
	query, args := s.db.SQL().Select("id").From(entsql.Table(s.spec.Table)).Where(entsql.EQ("code", code)).Limit(1).Query()
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	var id int64
	if rows.Next() {
		if err := rows.Scan(&id); err != nil {
			return 0, err
		}
	}
	return id, rows.Err()
}

func (s *Service) insert(ctx context.Context, cols []string, args []any) error {
	query, qargs := s.db.SQL().Insert(s.spec.Table).Columns(cols...).Values(args...).Query()
	_, err := s.db.ExecContext(ctx, query, qargs...)
	return err
}

func (s *Service) has(name string) bool {
	for _, c := range s.spec.Cols {
		if c.Name == name {
			return true
		}
	}
	return false
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// Create inserts a row. Only the Keep fields come from the request; everything else is a zero value
// except status (1) and create_at (now, ms).
func (s *Service) Create(ctx context.Context, p Params) error {
	sp := s.spec
	if !sp.Check(p) {
		logx.WithContext(ctx).Errorf("Create%s param invalid", sp.Name)
		return fmt.Errorf("%s", sp.CreateInvalid)
	}
	if sp.Dup != nil {
		val := p.str(sp.Dup.Field)
		n, err := s.count(ctx, sp.Table, sp.Dup.Col, val)
		if err != nil {
			return fmt.Errorf("Create%s|%v", sp.Name, err)
		}
		if n > 0 {
			return fmt.Errorf("%s", sp.Dup.Msg(val))
		}
	}

	cols, args := []string{}, []any{}
	if sp.KeepID && p.int64("id") != 0 {
		cols, args = append(cols, "id"), append(args, p.int64("id"))
	}
	for _, c := range sp.Cols {
		var v any
		switch {
		case c.Name == "status":
			v = int64(1)
			if sp.StatusFromReq && p.int64("status") != 0 {
				v = p.int64("status")
			}
		case c.Name == "create_at":
			v = s.now().UnixMilli()
		case contains(sp.Keep, c.Name):
			v = c.value(p[c.Name])
		default:
			v = c.zero()
		}
		cols, args = append(cols, c.Name), append(args, v)
	}
	if err := s.insert(ctx, cols, args); err != nil {
		logx.WithContext(ctx).Errorf("Create%s|%v", sp.Name, err)
		return fmt.Errorf("Create%s|%v", sp.Name, err)
	}
	if sp.KeepID && p.int64("id") != 0 && s.db.Dialect == dialect.Postgres {
		// an explicit id does not advance the sequence (MySQL did): a later automatic id would collide
		q := fmt.Sprintf("select setval(pg_get_serial_sequence('%s', 'id'), (select max(id) from %s))", sp.Table, sp.Table)
		if _, err := s.db.ExecContext(ctx, q); err != nil {
			logx.WithContext(ctx).Errorf("Create%s: advance id sequence: %v", sp.Name, err)
		}
	}
	return nil
}

// Insert writes one row of the table: values (keyed by column name) override each column's zero
// value, and JSON columns take Go values stored as JSON text. It is the building block for callers
// whose create rules differ from Create.
func (s *Service) Insert(ctx context.Context, values map[string]any) error {
	cols, args := []string{}, []any{}
	for _, c := range s.spec.Cols {
		v := c.zero()
		if x, ok := values[c.Name]; ok {
			v = c.value(x)
		}
		cols, args = append(cols, c.Name), append(args, v)
	}
	if err := s.insert(ctx, cols, args); err != nil {
		return fmt.Errorf("Insert%s|%v", s.spec.Name, err)
	}
	return nil
}

// Update changes the non-zero fields of the row found by id (preferred) or code.
func (s *Service) Update(ctx context.Context, p Params) error {
	sp := s.spec
	var where *entsql.Predicate
	switch {
	case p.int64("id") != 0:
		where = entsql.EQ("id", p.int64("id"))
	case sp.ByCode && p.str("code") != "":
		where = entsql.EQ("code", p.str("code"))
	default:
		return fmt.Errorf("id or code params invalid")
	}

	if sp.RenameCheck && p.int64("id") != 0 && p.str("code") != "" { // code is unique
		other, err := s.idByCode(ctx, p.str("code"))
		switch {
		case err != nil:
			return fmt.Errorf("Update%s|%v", sp.Name, err)
		case other != 0 && other != p.int64("id"):
			return fmt.Errorf("%s", sp.RenameMsg(p.str("code")))
		}
	}

	upd, sets := s.db.SQL().Update(sp.Table), 0
	for _, c := range sp.Cols {
		if sp.ServerStamp {
			// audit fields belong to the server: ignore what the client sent
			switch c.Name {
			case "create_at", "create_uid", "create_utype", "updates":
				continue
			case "update_at":
				upd.Set("update_at", s.now().UnixMilli())
				sets++
				continue
			}
		}
		if v, ok := p[c.Name]; ok && !isZero(v) {
			upd.Set(c.Name, c.value(v))
			sets++
		}
	}
	if sets == 0 {
		return fmt.Errorf("no rows updated")
	}
	query, args := upd.Where(where).Query()
	res, err := s.db.ExecContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("Update%s|%v", sp.Name, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("no rows updated")
	}
	if s.OnUpdated != nil {
		id := p.int64("id")
		if id == 0 { // located by code
			id, _ = s.idByCode(ctx, p.str("code"))
		}
		if id != 0 {
			s.OnUpdated(ctx, id)
		}
	}
	return nil
}

// Delete archives and removes rows by id. One failing id does not stop the others.
func (s *Service) Delete(ctx context.Context, ids []int64) error {
	if len(ids) == 0 {
		return fmt.Errorf("Delete%s param invalid", s.spec.Name)
	}
	var failed []string
	seen := map[int64]bool{}
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		if err := s.deleteOne(ctx, id); err != nil {
			failed = append(failed, fmt.Sprintf("%d: %v", id, err))
		}
	}
	if len(failed) > 0 {
		return fmt.Errorf("Delete%s failed for id [%s]", s.spec.Name, strings.Join(failed, "; "))
	}
	return nil
}

func (s *Service) deleteOne(ctx context.Context, id int64) error {
	sp := s.spec
	if id < 1 {
		return fmt.Errorf("param invalid")
	}
	n, err := s.count(ctx, sp.Table, "id", id)
	if err != nil {
		return fmt.Errorf("Get%sById|%v", sp.Name, err)
	}
	if n == 0 {
		if sp.NotFound != "" {
			return fmt.Errorf("%s", sp.NotFound)
		}
		return fmt.Errorf("%s not found", sp.Noun)
	}
	if sp.BeforeDelete != nil {
		if err := sp.BeforeDelete(ctx, s.db, id); err != nil {
			return err
		}
	}
	deleteAt := s.now().Unix()
	if sp.DeleteAtMillis {
		deleteAt = s.now().UnixMilli()
	}
	cols := `"` + strings.Join(colNames(sp.Cols), `", "`) + `"`
	// the CAST gives PostgreSQL the type of a parameter that appears in a select list
	archive := fmt.Sprintf(`insert into %s ("id", %s, "delete_utype", "delete_uid", "delete_notes", "delete_at") select "id", %s, 0, 0, '', CAST($1 AS bigint) from %s where "id" = $2`,
		sp.Deleted, cols, cols, sp.Table)
	err = s.transact(ctx, func(tx *vendordb.Tx) error {
		res, err := tx.ExecContext(ctx, archive, deleteAt, id)
		if err != nil {
			return fmt.Errorf("Delete%s archive fail: %v", sp.Name, err)
		}
		if a, _ := res.RowsAffected(); a == 0 {
			return fmt.Errorf("Delete%s archive fail: row vanished", sp.Name)
		}
		query, args := s.db.SQL().Delete(sp.Table).Where(entsql.EQ("id", id)).Query()
		if _, err := tx.ExecContext(ctx, query, args...); err != nil {
			return fmt.Errorf("Delete%s|%v", sp.Name, err)
		}
		return nil
	})
	if err != nil {
		logx.WithContext(ctx).Errorf("%v", err)
	}
	return err
}

func (s *Service) transact(ctx context.Context, fn func(tx *vendordb.Tx) error) error {
	tx, err := s.db.Tx(ctx)
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

// List returns one page, newest first, with every column. JSON columns come back as JSON values.
func (s *Service) List(ctx context.Context, index, size int64) (*bo.Listing, error) {
	sp := s.spec
	page, limit, offset := bo.Page(index, size)
	total, err := db.Count(ctx, s.db, s.db.SQL().Select(entsql.Count("*")).From(entsql.Table(sp.Table)))
	if err != nil {
		return nil, fmt.Errorf("Get%sList|%v", sp.Name, err)
	}
	sel := s.db.SQL().Select(append([]string{"id"}, colNames(sp.Cols)...)...).From(entsql.Table(sp.Table)).
		OrderBy(entsql.Desc("id")).Limit(int(limit)).Offset(int(offset))
	items, err := readRows(ctx, s.db, sel, sp.Cols)
	if err != nil {
		return nil, fmt.Errorf("Get%sList|%v", sp.Name, err)
	}
	return &bo.Listing{List: items, Count: total, Page: page}, nil
}

// readRows runs a selector of `id` followed by cols (in order) and returns one map per row.
// JSON columns come back decoded (numbers as float64, as encoding/json does); SQL NULL and JSON null
// both read as nil; NULL numbers and strings read as 0 and "".
func readRows(ctx context.Context, q db.Querier, sel *entsql.Selector, cols []Col) ([]map[string]any, error) {
	query, args := sel.Query()
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]map[string]any, 0)
	for rows.Next() {
		var id sql.NullInt64
		dest := make([]any, len(cols))
		for i, c := range cols {
			switch c.Kind {
			case Int:
				dest[i] = new(sql.NullInt64)
			case Str:
				dest[i] = new(sql.NullString)
			default:
				dest[i] = new(sql.RawBytes)
			}
		}
		if err := rows.Scan(append([]any{&id}, dest...)...); err != nil {
			return nil, err
		}
		it := map[string]any{"id": id.Int64}
		for i, c := range cols {
			switch d := dest[i].(type) {
			case *sql.NullInt64:
				it[c.Name] = d.Int64
			case *sql.NullString:
				it[c.Name] = d.String
			case *sql.RawBytes:
				var v any
				if len(*d) > 0 {
					_ = json.Unmarshal(*d, &v)
				}
				it[c.Name] = v
			}
		}
		items = append(items, it)
	}
	return items, rows.Err()
}

// DeletedExtra are the columns a *_deleted table adds to its live twin.
var DeletedExtra = []Col{{"delete_utype", Int}, {"delete_uid", Int}, {"delete_notes", Str}, {"delete_at", Int}}

// ReadAll returns every row of table (id plus cols), oldest id first, matching all of where. It is for callers
// that need a whole table, such as the hq-bo sync.
func ReadAll(ctx context.Context, d *db.Vendor, table string, cols []Col, where ...*entsql.Predicate) ([]map[string]any, error) {
	sel := d.SQL().Select(append([]string{"id"}, colNames(cols)...)...).From(entsql.Table(table)).OrderBy("id")
	if len(where) > 0 {
		sel.Where(entsql.And(where...))
	}
	return readRows(ctx, d, sel, cols)
}

// Live is the table's rows, Archived the same plus the delete_* columns of its *_deleted twin.
func (sp Spec) LiveCols() []Col { return sp.Cols }
func (sp Spec) ArchivedCols() []Col {
	return append(append([]Col{}, sp.Cols...), DeletedExtra...)
}
