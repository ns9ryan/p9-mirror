// Package top is the TOP vendor (Betby sportsbook). It signs the player token the Betby front end needs
// (ES256) and verifies the signed payload of every wallet callback (RS256).
//
// The two PEM keys are not in the database: they live in etcd next to the gateway settings, at
// <prefix>/pem/top_ec_private (PKCS8 EC private key) and <prefix>/pem/top_public_key (PKIX RSA public key).
package top

import (
	"context"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"sync"
	"time"

	"oa.98ent.com/p9/game-connector/pkg/core/vendorcfg"

	"github.com/golang-jwt/jwt/v5"
)

const Code = "TOP"

// GameKey is the single "game" every TOP sports bet is booked under.
const GameKey = "betby_sportsbook"

// Scale is TOP's amount unit: integer cents.
const Scale = 100

// Currency is what TOP wallets answer with.
const Currency = "USDT"

const (
	keyCacheTTL   = 5 * time.Minute
	tokenLifetime = time.Hour
)

// Config is t_vendor_config.settings for TOP.
type Config struct {
	MerchantCode string `json:"merchant_code"` // the brand id, also the token issuer
	SecretKey    string `json:"secret_key"`
	BaseAPIURL   string `json:"base_api_url"`
	LibraryURL   string `json:"library_url"` // the sportsbook renderer script
}

func (c *Config) Validate() error {
	if c.MerchantCode == "" {
		return errors.New("merchant_code is required")
	}
	return nil
}

// Keys reads the PEM keys through fetch (etcd in production) and keeps them for a few minutes.
type Keys struct {
	privName, pubName string // etcd pem/ names
	fetch             func(ctx context.Context, name string) (string, error)
	now               func() time.Time

	mu    sync.Mutex
	cache map[string]cached
}

type cached struct {
	pem string
	at  time.Time
}

// NewKeys reads the keys named top_ec_private and top_public_key. NewKeysNamed is for other vendors on the
// same protocol (Betby keeps its keys under other names).
func NewKeys(fetch func(ctx context.Context, name string) (string, error)) *Keys {
	return NewKeysNamed(fetch, "top_ec_private", "top_public_key")
}

func NewKeysNamed(fetch func(ctx context.Context, name string) (string, error), priv, pub string) *Keys {
	return &Keys{privName: priv, pubName: pub, fetch: fetch, now: time.Now, cache: map[string]cached{}}
}

func (k *Keys) pem(ctx context.Context, name string) (*pem.Block, error) {
	k.mu.Lock()
	c, ok := k.cache[name]
	k.mu.Unlock()
	if !ok || k.now().Sub(c.at) > keyCacheTTL {
		s, err := k.fetch(ctx, name)
		if err != nil {
			return nil, err
		}
		c = cached{pem: s, at: k.now()}
		k.mu.Lock()
		k.cache[name] = c
		k.mu.Unlock()
	}
	b, _ := pem.Decode([]byte(c.pem))
	if b == nil {
		return nil, fmt.Errorf("top: %s is not PEM", name)
	}
	return b, nil
}

// PlayerToken is the ES256 token the sportsbook front end starts with: issuer = brand, subject = player
// id, valid for an hour.
func (k *Keys) PlayerToken(ctx context.Context, brandID, userID, username, currency string) (string, error) {
	b, err := k.pem(ctx, k.privName)
	if err != nil {
		return "", err
	}
	if b.Type != "PRIVATE KEY" {
		return "", errors.New("top: private key is not PKCS8")
	}
	parsed, err := x509.ParsePKCS8PrivateKey(b.Bytes)
	if err != nil {
		return "", fmt.Errorf("top: parse private key: %w", err)
	}
	key, ok := parsed.(*ecdsa.PrivateKey)
	if !ok {
		return "", errors.New("top: private key is not an EC key")
	}
	jti := make([]byte, 8)
	_, _ = rand.Read(jti)
	now := time.Now()
	return jwt.NewWithClaims(jwt.SigningMethodES256, jwt.MapClaims{
		"iss": brandID, "sub": userID, "name": username, "iat": now.Unix(), "exp": now.Add(tokenLifetime).Unix(),
		"jti": hex.EncodeToString(jti), "lang": "en", "currency": currency,
	}).SignedString(key)
}

// Payload verifies a callback's RS256 JWT with Betby's public key and returns the "payload" claim as JSON.
func (k *Keys) Payload(ctx context.Context, token string) ([]byte, error) {
	b, err := k.pem(ctx, k.pubName)
	if err != nil {
		return nil, err
	}
	pub, err := x509.ParsePKIXPublicKey(b.Bytes)
	if err != nil {
		return nil, fmt.Errorf("top: parse public key: %w", err)
	}
	rsaPub, ok := pub.(*rsa.PublicKey)
	if !ok {
		return nil, errors.New("top: public key is not RSA")
	}
	parsed, err := jwt.Parse(token, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodRSA); !ok {
			return nil, fmt.Errorf("unexpected signing method %v", t.Header["alg"])
		}
		return rsaPub, nil
	})
	if err != nil {
		return nil, fmt.Errorf("top: invalid token: %w", err)
	}
	if !parsed.Valid {
		return nil, errors.New("top: invalid token")
	}
	claims, _ := parsed.Claims.(jwt.MapClaims)
	return json.Marshal(claims["payload"])
}

// LoadConfig is a shortcut for the vendor settings.
func LoadConfig(ctx context.Context, s *vendorcfg.Store) (Config, error) {
	return vendorcfg.Load[Config](ctx, s, Code)
}
