// Package vendorcfg loads per-vendor settings from the t_vendor_config table.
//
// The database is the only source: no YAML defaults and no silent fallback. A vendor
// with no row (or empty settings) is an error the caller must surface, instead of
// quietly running with blank credentials.
//
// Reads go Redis -> database. The Redis key and payload match the legacy gateway
// ("vendor:config:<code>", the full row as JSON), so an edit that invalidates the key
// in the old service is seen here immediately while both run side by side.
package vendorcfg

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

var ErrNotConfigured = errors.New("vendor config not found or empty")

// Row is one t_vendor_config row. JSON tags match the legacy cached payload.
type Row struct {
	Id       int64           `json:"id"`
	Code     string          `json:"code"`
	Settings json.RawMessage `json:"settings"`
	Notes    string          `json:"notes"`
	UpdateAt int64           `json:"update_at"`
	CreateAt int64           `json:"create_at"`
}

// Finder reads a row from the database. Returns (nil, nil) when there is no row.
type Finder func(ctx context.Context, code string) (*Row, error)

// KV is the small slice of Redis this package needs.
type KV interface {
	Get(ctx context.Context, key string) (val string, found bool, err error)
	Set(ctx context.Context, key, val string, ttl time.Duration) error
	Del(ctx context.Context, key string) error
}

type Store struct {
	find Finder
	kv   KV
	ttl  time.Duration
}

// New returns a Store. A ttl <= 0 means 5 minutes (legacy default).
func New(find Finder, kv KV, ttl time.Duration) *Store {
	if ttl <= 0 {
		ttl = 5 * time.Minute
	}
	return &Store{find: find, kv: kv, ttl: ttl}
}

func key(code string) string { return "vendor:config:" + code }

// Invalidate drops the cached row; call it after the admin API changes a config.
func (s *Store) Invalidate(ctx context.Context, code string) error {
	return s.kv.Del(ctx, key(code))
}

func (s *Store) row(ctx context.Context, code string) (*Row, error) {
	if val, ok, err := s.kv.Get(ctx, key(code)); err == nil && ok {
		var r Row
		if json.Unmarshal([]byte(val), &r) == nil {
			return &r, nil
		}
		// ponytail: a corrupt cache entry falls through to the database and is overwritten below.
	}
	r, err := s.find(ctx, code)
	if err != nil || r == nil {
		return r, err
	}
	if b, err := json.Marshal(r); err == nil {
		_ = s.kv.Set(ctx, key(code), string(b), s.ttl) // cache is best-effort
	}
	return r, nil
}

// Validator may be implemented by a vendor's config type to reject incomplete settings.
type Validator interface{ Validate() error }

// Load returns the settings for code decoded into T. Never call it once at startup and
// keep the result: credentials can change in the database, so call it per use.
func Load[T any](ctx context.Context, s *Store, code string) (T, error) {
	var out T
	r, err := s.row(ctx, code)
	if err != nil {
		return out, fmt.Errorf("vendorcfg %s: %w", code, err)
	}
	if r == nil || len(r.Settings) == 0 || string(r.Settings) == "null" {
		return out, fmt.Errorf("vendorcfg %s: %w", code, ErrNotConfigured)
	}
	if err := json.Unmarshal(r.Settings, &out); err != nil {
		return out, fmt.Errorf("vendorcfg %s: decode settings: %w", code, err)
	}
	if v, ok := any(&out).(Validator); ok {
		if err := v.Validate(); err != nil {
			return out, fmt.Errorf("vendorcfg %s: %w", code, err)
		}
	}
	return out, nil
}
