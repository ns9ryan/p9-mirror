package deps

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"oa.98ent.com/p9/game-connector/ent/vendordb"
	"oa.98ent.com/p9/game-connector/pkg/config"
	"oa.98ent.com/p9/game-connector/pkg/core/vendorcfg"
	"oa.98ent.com/p9/game-connector/pkg/infra/db"
	"oa.98ent.com/p9/game-connector/pkg/ledger/walletflow"
	"oa.98ent.com/p9/game-connector/pkg/util/currency"
	"oa.98ent.com/p9/game-connector/pkg/vendors/sevenstar"
	"oa.98ent.com/p9/game-connector/pkg/vendors/softswiss"
	"oa.98ent.com/p9/game-connector/pkg/vendors/wc"

	"github.com/zeromicro/go-zero/core/stores/redis"
)

func openRedis(c config.Redis) (*redis.Redis, error) {
	if c.DB != 0 {
		// go-zero's redis client always uses DB 0.
		return nil, fmt.Errorf("redis rdb=%d is not supported (go-zero uses DB 0)", c.DB)
	}
	return redis.NewRedis(redis.RedisConf{
		Host: fmt.Sprintf("%s:%d", c.Host, c.Port), Type: redis.NodeType, Pass: c.Password, Tls: c.TLS,
	})
}

// redisKV adapts go-zero redis to vendorcfg.KV.
type redisKV struct{ r *redis.Redis }

func (k redisKV) Get(ctx context.Context, key string) (string, bool, error) {
	v, err := k.r.GetCtx(ctx, key)
	return v, err == nil && v != "", err
}

func (k redisKV) Set(ctx context.Context, key, val string, ttl time.Duration) error {
	return k.r.SetexCtx(ctx, key, val, int(ttl.Seconds()))
}

func (k redisKV) Del(ctx context.Context, key string) error {
	_, err := k.r.DelCtx(ctx, key)
	return err
}

// vendorFinder reads t_vendor_config (game-vendor DB).
func vendorFinder(store db.VendorConfigStore) vendorcfg.Finder {
	return func(ctx context.Context, code string) (*vendorcfg.Row, error) {
		row, err := store.FindOneByCode(ctx, code)
		if vendordb.IsNotFound(err) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		r := &vendorcfg.Row{Id: row.ID, Code: row.Code, Notes: row.Notes, UpdateAt: row.UpdateAt, CreateAt: row.CreateAt}
		if row.Settings != "" {
			r.Settings = []byte(row.Settings)
		}
		return r, nil
	}
}

// noProfiles stands in for the player profile SoftSwiss needs, which game-user-service owns. SoftSwiss launch
// fails until that service offers it.
type noProfiles struct{}

func (noProfiles) Profile(context.Context, string) (*softswiss.Profile, error) {
	return nil, errors.New("player profile is not available yet (needs game-user-service)")
}

// currencyCache implements launch.CurrencyCache; key and TTL match the legacy gateway
// (usercurr_<id>, cache.user_expired seconds) because wallet callbacks read it.
type currencyCache struct {
	r   *redis.Redis
	ttl func() int // seconds; 0 = no expiry
}

func (c currencyCache) SetUserCurrency(ctx context.Context, userID int64, ccy string) error {
	if userID == 0 || ccy == "" {
		return nil
	}
	key := fmt.Sprintf("usercurr_%d", userID)
	if ttl := c.ttl(); ttl > 0 {
		return c.r.SetexCtx(ctx, key, ccy, ttl)
	}
	return c.r.SetCtx(ctx, key, ccy)
}

// vendorCodeAlias maps the vendor codes callbacks use to the canonical codes stored in
// t_vendor_config.code (legacy table in service.go).
var vendorCodeAlias = map[string]string{
	"LG_":    "LUCIFERGAMING",
	"BP_":    "HEIBAO",
	"MT_CQ9": "CQ9",
}

// currencySource implements walletflow.Currencies.
type currencySource struct {
	rds *redis.Redis
	cfg *vendorcfg.Store
}

// UserCurrency reads the currency cached at login.
func (c currencySource) UserCurrency(ctx context.Context, userID int64) string {
	id := strconv.FormatInt(userID, 10)
	if v, err := c.rds.GetCtx(ctx, "usercurr_"+id); err == nil && v != "" {
		return v
	}
	return ""
}

// VendorCurrencies returns the currencies listed in the vendor config's "currency" setting
// (for example "usdt,usd"), or nil when none is configured.
func (c currencySource) VendorCurrencies(ctx context.Context, venCode string) []string {
	if alias, ok := vendorCodeAlias[venCode]; ok {
		venCode = alias
	}
	s, err := vendorcfg.Load[struct {
		Currency string `json:"currency"`
	}](ctx, c.cfg, venCode)
	if err != nil {
		return nil // not configured: the player's currency is used (legacy)
	}
	return currency.ParseList(s.Currency)
}

// redisBlacklist implements adminauth.Blacklist (revoked admin tokens) on Redis.
type redisBlacklist struct{ r *redis.Redis }

func (b redisBlacklist) Revoked(ctx context.Context, key string) (bool, error) {
	return b.r.ExistsCtx(ctx, key)
}

func (b redisBlacklist) Revoke(ctx context.Context, key string, ttl time.Duration) error {
	secs := int(ttl.Seconds()) + 1 // round up so the entry never expires before the token does
	return b.r.SetexCtx(ctx, key, "revoked", secs)
}

// flowBalance is the wallet balance of a player by account name, for the launchers that tell their vendor how much
// the player brings. It reads s.Flow when called: the flow is built after the launchers are registered.
type flowBalance struct{ s *Deps }

func (b flowBalance) Balance(ctx context.Context, username string) (*walletflow.Balance, error) {
	return b.s.Flow.BalanceOf(ctx, "", username, "USD")
}

// sevenstarBalance is the wallet balance of a player by account name, for SevenStar's login (it is told the balance).
// It reads s.Flow when called: the flow is built after the launchers are registered.
type sevenstarBalance struct{ s *Deps }

func (b sevenstarBalance) Balance(ctx context.Context, username string) (*walletflow.Balance, error) {
	return b.s.Flow.BalanceOf(ctx, sevenstar.Code, username, sevenstar.Currency)
}

// wcBalance is the wallet balance of a player by account name, for WHITECLIFF's login (its auth call carries the balance). It
// reads s.Flow when called: the flow is built after the launchers are registered.
type wcBalance struct{ s *Deps }

func (b wcBalance) Balance(ctx context.Context, username, ccy string) (*walletflow.Balance, error) {
	return b.s.Flow.BalanceOf(ctx, wc.Code, username, ccy)
}
