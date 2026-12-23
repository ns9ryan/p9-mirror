// Package bovendorconfig is the back-office CRUD for t_vendor_config (vendor credentials/settings).
//
// The gateway reads these rows through a Redis cache (internal/core/vendorcfg), so every create, update
// and delete must clear the cache for the codes it touched; otherwise old credentials keep being
// used until the cache expires.
package bovendorconfig

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/ent/vendordb"

	"github.com/zeromicro/go-zero/core/logx"
)

type base struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func newBase(ctx context.Context, svcCtx *svc.ServiceContext) base {
	return base{Logger: logx.WithContext(ctx), ctx: ctx, svcCtx: svcCtx}
}

// Item is one config row in a list response (same JSON as the legacy model).
type Item struct {
	Id       int64          `json:"id"`
	Code     string         `json:"code"`
	Settings map[string]any `json:"settings"`
	Notes    string         `json:"notes"`
	UpdateAt int64          `json:"update_at"`
	CreateAt int64          `json:"create_at"`
}

func toItem(r *vendordb.VendorConfig) *Item {
	it := &Item{Id: r.ID, Code: r.Code, Notes: r.Notes, UpdateAt: r.UpdateAt, CreateAt: r.CreateAt}
	if r.Settings != "" {
		_ = json.Unmarshal([]byte(r.Settings), &it.Settings) // a malformed value shows as null
	}
	return it
}

// settingsJSON stores nil settings as {} so the column never holds the string "null".
func settingsJSON(m map[string]any) (string, error) {
	if m == nil {
		m = map[string]any{}
	}
	b, err := json.Marshal(m)
	if err != nil {
		return "", fmt.Errorf("settings are not valid JSON: %w", err)
	}
	return string(b), nil
}

// invalidate clears the cached rows for codes. Every failure is reported: the database is already
// changed, and the operator must know the cache still holds the old values.
func (b base) invalidate(codes ...string) error {
	var failed []error
	seen := map[string]bool{}
	for _, code := range codes {
		if code == "" || seen[code] {
			continue
		}
		seen[code] = true
		if err := b.svcCtx.VendorCfg.Invalidate(b.ctx, code); err != nil {
			b.Errorf("InvalidateVendorConfigCache|code=%s|%v", code, err)
			failed = append(failed, fmt.Errorf("%s: %w", code, err))
		}
	}
	if len(failed) > 0 {
		return fmt.Errorf("saved, but vendor config cache invalidation failed (cached values stay until expiry): %w", errors.Join(failed...))
	}
	return nil
}

func isNotFound(err error) bool { return vendordb.IsNotFound(err) }

// failed joins the per-id failure messages like the legacy "<name> failed for id [..]".
func failed(name string, msgs []string) error {
	return fmt.Errorf("%s failed for id [%s]", name, strings.Join(msgs, "; "))
}
