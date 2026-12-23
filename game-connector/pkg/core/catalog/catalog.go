// Package catalog answers the "what does this vendor call it" questions that every
// launcher asks: the vendor's code for a language, and whether a game may be launched.
package catalog

import (
	"context"
	"errors"
	"fmt"

	"oa.98ent.com/p9/game-connector/ent/vendordb"
	"oa.98ent.com/p9/game-connector/ent/vendordb/game"
	"oa.98ent.com/p9/game-connector/ent/vendordb/predicate"
	"oa.98ent.com/p9/game-connector/pkg/infra/db"

	"github.com/zeromicro/go-zero/core/stores/redis"
)

type Catalog struct {
	vendorDB *db.Vendor // ns9-game-vendor
	rds      *redis.Redis
}

func New(vendorDB *db.Vendor, rds *redis.Redis) *Catalog {
	return &Catalog{vendorDB: vendorDB, rds: rds}
}

// Lang, Curr and Device translate one of our codes into the vendor's (e.g. language "en-US" -> "en").
// ponytail: they always answer the caller's fallback. The mappings point at rows of another service's tables,
// which the gateway no longer reads; implement them when currency, language and device are redesigned.
func (c *Catalog) Lang(_ context.Context, _, _, fallback string) string { return fallback }

func (c *Catalog) Curr(_ context.Context, _, _, fallback string) string { return fallback }

func (c *Catalog) Device(_ context.Context, _, _, fallback string) string { return fallback }

var (
	ErrGameNotFound = errors.New("game not found")
	ErrGameInactive = errors.New("game status not active")
)

// ValidateGame checks the game exists. Legacy rule kept as-is: only status 0 is rejected
// (status 2 "Paused" still launches); tighten here if paused games must be blocked.
// ponytail: no game cache, one indexed query per login; add the legacy t_game cache if login latency matters.
func (c *Catalog) ValidateGame(ctx context.Context, venKey string) error {
	if venKey == "" {
		return errors.New("invalid game id")
	}
	g, err := c.vendorDB.Game.Query().Where(game.VenKey(venKey)).First(ctx)
	if vendordb.IsNotFound(err) {
		return ErrGameNotFound
	}
	if err != nil {
		return fmt.Errorf("failed to get game: %w", err)
	}
	if g.Status == 0 {
		return ErrGameInactive
	}
	return nil
}

var (
	ErrVendorNotFound = errors.New("vendor not found")
	ErrVendorInactive = errors.New("vendor status not active")
)

// vendorOfGameTTL bounds how long a "game and vendor are enabled" answer is trusted.
// The legacy gateway cached the game for 24h; a disabled game should stop taking bets sooner.
const vendorOfGameTTL = 5 * 60

// VendorOfGame validates a vendor game key and returns the code of the vendor that owns it
// (the value game-vendor-service expects as ven_code). parentVenCode scopes the lookup to
// games whose code contains it (legacy rule); pass "" to match on the key alone. Same checks
// as the legacy ValidateGame + ValidateVendor: only status 0 means disabled.
// ponytail: only successful answers are cached; failures always re-query.
func (c *Catalog) VendorOfGame(ctx context.Context, venKey, parentVenCode string) (string, error) {
	if venKey == "" {
		return "", errors.New("invalid game id")
	}
	ck := fmt.Sprintf("gvg2:vendor_of_game:%s:%s", parentVenCode, venKey)
	if v, err := c.rds.GetCtx(ctx, ck); err == nil && v != "" {
		return v, nil
	}

	g, err := c.findGame(ctx, game.VenKey(venKey), parentVenCode)
	if err != nil {
		return "", err
	}
	if g.Status == 0 {
		return "", ErrGameInactive
	}

	v, err := c.vendorDB.Vendor.Get(ctx, g.VenID)
	switch {
	case vendordb.IsNotFound(err):
		return "", ErrVendorNotFound
	case err != nil:
		return "", fmt.Errorf("failed to get vendor: %w", err)
	}
	if v.Status == 0 {
		return "", ErrVendorInactive
	}
	_ = c.rds.SetexCtx(ctx, ck, v.Code, vendorOfGameTTL)
	return v.Code, nil
}

// findGame is the first game matching by, narrowed to games whose code contains parentVenCode when given.
func (c *Catalog) findGame(ctx context.Context, by predicate.Game, parentVenCode string) (*vendordb.Game, error) {
	q := c.vendorDB.Game.Query().Where(by)
	if parentVenCode != "" {
		q.Where(game.CodeContains(parentVenCode))
	}
	g, err := q.First(ctx)
	switch {
	case vendordb.IsNotFound(err):
		return nil, ErrGameNotFound
	case err != nil:
		return nil, fmt.Errorf("failed to get game: %w", err)
	}
	return g, nil
}

// GameCat is the category id of the vendor's game (the part of a game's code that tells a slot from a
// live table). parentVenCode narrows the lookup like VendorOfGame.
func (c *Catalog) GameCat(ctx context.Context, venKey, parentVenCode string) (int64, error) {
	cat, _, err := c.GameInfo(ctx, venKey, parentVenCode)
	return cat, err
}

// GameInfo is the category id and the vendor's own game id (t_game.ven_game_id, for example a live table id) of the
// vendor's game. parentVenCode narrows the lookup like VendorOfGame.
func (c *Catalog) GameInfo(ctx context.Context, venKey, parentVenCode string) (cat int64, venGameID string, err error) {
	if venKey == "" {
		return 0, "", errors.New("invalid game id")
	}
	g, err := c.findGame(ctx, game.VenKey(venKey), parentVenCode)
	if err != nil {
		return 0, "", err
	}
	return g.CatID, g.VenGameID, nil
}

// KeyOfGameName is the ven_key of the game the vendor shows under venName (t_game.ven_name). Some vendors name
// the game in a callback by its display name instead of its key. parentVenCode narrows the lookup like
// VendorOfGame. Status is not checked here: VendorOfGame does that when the key is used.
func (c *Catalog) KeyOfGameName(ctx context.Context, venName, parentVenCode string) (string, error) {
	if venName == "" {
		return "", errors.New("invalid game name")
	}
	g, err := c.findGame(ctx, game.VenName(venName), parentVenCode)
	if err != nil {
		return "", err
	}
	return g.VenKey, nil
}
