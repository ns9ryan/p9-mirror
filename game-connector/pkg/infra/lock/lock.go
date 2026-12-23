// Package lock is the platform's distributed lock, on the same Redis and with the same key
// names as the legacy gateway (common/redsync), so old and new instances exclude each other
// while both run. It cannot use go-zero's Redis client: the lock Redis is configured separately
// (<prefix>/redsync) and usually on a non-zero DB, which that client does not support.
package lock

import (
	"context"
	"crypto/tls"
	"fmt"
	"time"

	"oa.98ent.com/p9/game-connector/pkg/config"

	"github.com/go-redsync/redsync/v4"
	"github.com/go-redsync/redsync/v4/redis/goredis/v9"
	rdb "github.com/redis/go-redis/v9"
)

// UserKey is the per-player lock name every wallet mutation takes (rs:game_connector:...,
// its own namespace: it does not share Redis with the legacy gateway). Handlers and sweepers share it, so they exclude each other.
func UserKey(userID int64) string {
	return fmt.Sprintf("rs:game_connector:game_user:id:%d", userID)
}

// Options tune a Locker. Zero values mean the legacy behavior: a 30s lock and redsync's default
// retry policy (32 tries, 500ms apart, so a contended caller waits up to about 16s).
type Options struct {
	Expiry     time.Duration
	Tries      int
	RetryDelay time.Duration
}

type Locker struct {
	rs  *redsync.Redsync
	opt []redsync.Option
}

// New connects to the lock Redis.
func New(c config.Redsync, o Options) *Locker {
	ro := &rdb.Options{Network: "tcp", Addr: c.Addr, Username: c.Username, Password: c.Password, DB: c.DB, PoolSize: c.PoolSize}
	if c.TLS {
		ro.TLSConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	}
	if o.Expiry <= 0 {
		o.Expiry = 30 * time.Second
	}
	opts := []redsync.Option{redsync.WithExpiry(o.Expiry)}
	if o.Tries > 0 {
		opts = append(opts, redsync.WithTries(o.Tries))
	}
	if o.RetryDelay > 0 {
		opts = append(opts, redsync.WithRetryDelay(o.RetryDelay))
	}
	return &Locker{rs: redsync.New(goredis.NewPool(rdb.NewClient(ro))), opt: opts}
}

// Lock waits for the named lock and returns the function that releases it.
// It fails when ctx ends or the retries run out.
func (l *Locker) Lock(ctx context.Context, name string) (unlock func(), err error) {
	m := l.rs.NewMutex(name, l.opt...)
	if err := m.LockContext(ctx); err != nil {
		return nil, fmt.Errorf("lock %s: %w", name, err)
	}
	return func() {
		// Release with a fresh context: the request ctx may already be cancelled by the time we unwind.
		rctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, _ = m.UnlockContext(rctx)
	}, nil
}

// LockUser takes the player's wallet lock (see UserKey).
func (l *Locker) LockUser(ctx context.Context, userID int64) (unlock func(), err error) {
	return l.Lock(ctx, UserKey(userID))
}

// TryLock takes the named lock once, without waiting, for at most expiry. ok is false when someone
// else holds it. Background jobs use it so only one instance runs a tick.
func (l *Locker) TryLock(ctx context.Context, name string, expiry time.Duration) (unlock func(), ok bool) {
	m := l.rs.NewMutex(name, redsync.WithExpiry(expiry), redsync.WithTries(1))
	if err := m.LockContext(ctx); err != nil {
		return nil, false
	}
	return func() {
		rctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, _ = m.UnlockContext(rctx)
	}, true
}
