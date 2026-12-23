package sweep

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/zeromicro/go-zero/core/stores/redis"
)

// Queue is one vendor's list of bets that were opened but not yet settled, plus the cursor into the
// vendor's settled-round stream. The Redis keys are the legacy ones (internal/cache/*_settle.go):
// wallet:<name>:settle:pending (ZSET, member "<player>|<betNo>", score = enqueue time in ms) and
// wallet:<name>:settle:cursor (unix seconds). The gateway's own Redis (db 0) holds them.
type Queue struct {
	rds     *redis.Redis
	pending string
	cursor  string
}

func NewQueue(rds *redis.Redis, name string) *Queue {
	return &Queue{rds: rds, pending: "wallet:" + name + ":settle:pending", cursor: "wallet:" + name + ":settle:cursor"}
}

// NewQueueKeys is NewQueue for a vendor whose legacy sweeper used other Redis keys (ATG: wallet:atg:vb_pending
// and wallet:atg:txn:cursor); the old and the new gateway then share one queue.
func NewQueueKeys(rds *redis.Redis, pending, cursor string) *Queue {
	return &Queue{rds: rds, pending: pending, cursor: cursor}
}

type Pending struct {
	PlayerID, BetNo string
	EnqueuedAtMs    int64
}

func member(playerID, betNo string) string { return playerID + "|" + betNo }

// Enqueue adds a bet; one already queued keeps its original enqueue time (ZADD NX).
func (q *Queue) Enqueue(ctx context.Context, playerID, betNo string) error {
	if playerID == "" || betNo == "" {
		return errors.New("playerID and betNo are required")
	}
	_, err := q.rds.ZaddnxCtx(ctx, q.pending, time.Now().UnixMilli(), member(playerID, betNo))
	return err
}

func (q *Queue) Dequeue(ctx context.Context, playerID, betNo string) error {
	_, err := q.rds.ZremCtx(ctx, q.pending, member(playerID, betNo))
	return err
}

func (q *Queue) Count(ctx context.Context) (int, error) { return q.rds.ZcardCtx(ctx, q.pending) }

// EarliestMs is the enqueue time of the oldest queued bet (ok=false when the queue is empty).
func (q *Queue) EarliestMs(ctx context.Context) (ms int64, ok bool, err error) {
	ps, err := q.rds.ZrangeWithScoresCtx(ctx, q.pending, 0, 0)
	if err != nil || len(ps) == 0 {
		return 0, false, err
	}
	return ps[0].Score, true, nil
}

// Queued reports which of the player's bets are still queued.
func (q *Queue) Queued(ctx context.Context, playerID string, betNos []string) (map[string]bool, error) {
	out := make(map[string]bool, len(betNos))
	for _, b := range betNos {
		if _, err := q.rds.ZscoreCtx(ctx, q.pending, member(playerID, b)); err == nil {
			out[b] = true
		} else if !errors.Is(err, redis.Nil) {
			return nil, err
		}
	}
	return out, nil
}

// Stale lists up to limit bets queued at or before olderThanMs. Members that do not parse are skipped.
func (q *Queue) Stale(ctx context.Context, olderThanMs int64, limit int) ([]Pending, error) {
	ps, err := q.rds.ZrangebyscoreWithScoresAndLimitCtx(ctx, q.pending, 0, olderThanMs, 0, limit)
	if err != nil {
		return nil, err
	}
	var out []Pending
	for _, p := range ps {
		player, bet, ok := strings.Cut(p.Key, "|")
		if !ok {
			continue
		}
		out = append(out, Pending{PlayerID: player, BetNo: bet, EnqueuedAtMs: p.Score})
	}
	return out, nil
}

// Cursor is 0 when none was saved yet.
func (q *Queue) Cursor(ctx context.Context) (int64, error) {
	v, err := q.rds.GetCtx(ctx, q.cursor)
	if err != nil || v == "" {
		return 0, err
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("cursor %q: %w", v, err)
	}
	return n, nil
}

func (q *Queue) SetCursor(ctx context.Context, sec int64) error {
	return q.rds.SetCtx(ctx, q.cursor, strconv.FormatInt(sec, 10))
}
