// Package betby is the Betby vendor. It speaks the same protocol as TOP (see vendors/top and logic/top);
// only the names differ: the wallet code, the game key, the answer currency and the etcd key names.
package betby

import (
	"context"
	"errors"
	"strconv"

	"oa.98ent.com/p9/game-connector/pkg/core/vendorcfg"
	"oa.98ent.com/p9/game-connector/pkg/vendors/top"

	"github.com/zeromicro/go-zero/core/logx"
)

const (
	Code     = "BETBY"
	GameKey  = "Sports-0"
	Currency = "USD"
)

// NewKeys reads Betby's PEM keys from etcd pem/ec_private and pem/public_key.
func NewKeys(fetch func(ctx context.Context, name string) (string, error)) *top.Keys {
	return top.NewKeysNamed(fetch, "ec_private", "public_key")
}

// Config is t_vendor_config.settings for BETBY. Only the brand id is needed here: the signing keys are in
// etcd, not in the database.
type Config struct {
	MerchantCode string `json:"merchant_code"` // the brand id, also the token issuer
}

func (c *Config) Validate() error {
	if c.MerchantCode == "" {
		return errors.New("merchant_code is required")
	}
	return nil
}

func LoadConfig(ctx context.Context, s *vendorcfg.Store) (Config, error) {
	return vendorcfg.Load[Config](ctx, s, Code)
}

// Mint signs the Betby player token and returns it with the brand id. The account is always derived from the
// user id. It checks nothing about the player: game-user-service does that. Used by the HTTP route and the
// gRPC GetSportsToken.
func Mint(ctx context.Context, s *vendorcfg.Store, keys *top.Keys, userID string) (token, brandID string, err error) {
	id, _ := strconv.ParseInt(userID, 10, 64)
	account := "user" + strconv.FormatInt(id, 10)

	cfg, err := LoadConfig(ctx, s)
	if err != nil {
		logx.WithContext(ctx).Errorf("[login|betby|u=%s] config: %v", userID, err)
		return "", "", err
	}
	if token, err = keys.PlayerToken(ctx, cfg.MerchantCode, userID, account, Currency); err != nil {
		logx.WithContext(ctx).Errorf("[login|betby|u=%s] token: %v", userID, err)
		return "", "", err
	}
	return token, cfg.MerchantCode, nil
}
