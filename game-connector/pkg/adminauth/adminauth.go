// Package adminauth issues and checks the back-office admin JWTs.
//
// Tokens are HS512 with the legacy claims (Uid, UserAgent), so a token issued by the legacy
// gateway verifies here when both use the same secret. The secret comes from config on every call
// (it can be rotated in etcd without a restart) and is never hard-coded. Logout revokes a token
// through a Redis blacklist with the legacy key (jwt_blacklist:<md5 of token>).
package adminauth

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

var (
	ErrNotConfigured = errors.New("admin auth is not configured")
	ErrInvalid       = errors.New("invalid token")
	ErrRevoked       = errors.New("token revoked")
)

// Claims are the legacy token claims. The field names are part of the token format.
type Claims struct {
	jwt.RegisteredClaims
	Uid       int64
	UserAgent string
}

// Settings is the part of config the package needs. Secret empty means "not configured".
type Settings struct {
	Secret      string
	ExpireHours int // 0 = 3600, the legacy lifetime
}

// Blacklist stores revoked tokens until they would have expired anyway.
type Blacklist interface {
	Revoked(ctx context.Context, key string) (bool, error)
	Revoke(ctx context.Context, key string, ttl time.Duration) error
}

type Auth struct {
	settings func() Settings
	bl       Blacklist
	now      func() time.Time
}

// New builds an Auth. settings is called on each use so config changes apply immediately.
func New(settings func() Settings, bl Blacklist) *Auth {
	return &Auth{settings: settings, bl: bl, now: time.Now}
}

func (a *Auth) secret() ([]byte, Settings, error) {
	s := a.settings()
	if s.Secret == "" {
		return nil, s, ErrNotConfigured
	}
	return []byte(s.Secret), s, nil
}

// Issue signs a token for an admin.
func (a *Auth) Issue(uid int64, userAgent string) (string, error) {
	key, s, err := a.secret()
	if err != nil {
		return "", err
	}
	hours := s.ExpireHours
	if hours <= 0 {
		hours = 3600
	}
	claims := Claims{
		RegisteredClaims: jwt.RegisteredClaims{ExpiresAt: jwt.NewNumericDate(a.now().Add(time.Duration(hours) * time.Hour))},
		Uid:              uid, UserAgent: userAgent,
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS512, claims).SignedString(key)
}

// Verify checks signature, expiry and the revocation list, and returns the claims.
func (a *Auth) Verify(ctx context.Context, token string) (*Claims, error) {
	key, _, err := a.secret()
	if err != nil {
		return nil, err
	}
	claims := &Claims{}
	// Only HS512 is accepted: a token signed with another algorithm (or "none") must not pass.
	t, err := jwt.ParseWithClaims(token, claims, func(*jwt.Token) (any, error) { return key, nil },
		jwt.WithValidMethods([]string{jwt.SigningMethodHS512.Alg()}), jwt.WithTimeFunc(a.now))
	if err != nil || !t.Valid || claims.Uid == 0 || claims.ExpiresAt == nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	if revoked, err := a.bl.Revoked(ctx, blacklistKey(token)); err != nil {
		return nil, fmt.Errorf("revocation check: %w", err) // fail closed when Redis is down
	} else if revoked {
		return nil, ErrRevoked
	}
	return claims, nil
}

// Revoke blacklists a token until its expiry. An already-expired token needs no entry.
func (a *Auth) Revoke(ctx context.Context, token string, expires time.Time) error {
	ttl := expires.Sub(a.now())
	if ttl <= 0 {
		return nil
	}
	return a.bl.Revoke(ctx, blacklistKey(token), ttl)
}

func blacklistKey(token string) string {
	sum := md5.Sum([]byte(token))
	return "jwt_blacklist:" + hex.EncodeToString(sum[:])
}
