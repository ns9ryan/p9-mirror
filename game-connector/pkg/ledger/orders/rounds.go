package orders

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"time"

	"oa.98ent.com/p9/game-connector/ent/vendordb"
	"oa.98ent.com/p9/game-connector/ent/vendordb/gameordertrack"

	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/core/stores/redis"
)

// The vendors that settle a whole round with one payout (WM) append every later bet onto the round's first
// bet. A bet appended onto another carries the earlier one's IntTransId in LastIntTransId, which is how the
// chain is found. These helpers work on the player's order list; the Store methods below read it from Redis.

// OpenBets are the round's bets that no settle has closed yet, oldest first. A bet is closed when a settle
// record has the same OrderID, or when a settle record points (LastIntTransId) at the head of its chain.
func OpenBets(all []*Info, roundID string) []*Info {
	byInt := map[string]*Info{}
	for _, o := range all {
		if o != nil && o.RoundID == roundID && o.TransType == "bet" {
			byInt[o.IntTransId] = o
		}
	}
	closedOrder, closedTrans := map[string]bool{}, map[string]bool{}
	for _, o := range all {
		if o == nil || o.RoundID != roundID || o.TransType != "settle" {
			continue
		}
		closedOrder[o.OrderID] = true
		if head := byInt[o.LastIntTransId]; o.LastIntTransId != "" && head != nil {
			for _, m := range Chain(all, roundID, head) {
				closedTrans[m.TransId] = true
			}
		}
	}
	var open []*Info
	for _, o := range all {
		if o != nil && o.RoundID == roundID && o.TransType == "bet" && !closedOrder[o.OrderID] && !closedTrans[o.TransId] {
			open = append(open, o)
		}
	}
	sort.SliceStable(open, func(i, j int) bool { return open[i].CreateTime.Before(open[j].CreateTime) })
	return open
}

// Chain is head plus every bet of the round appended onto it, and onto those.
func Chain(all []*Info, roundID string, head *Info) []*Info {
	if head == nil {
		return nil
	}
	children := map[string][]*Info{}
	for _, o := range all {
		if o != nil && o.RoundID == roundID && o.TransType == "bet" && o.LastIntTransId != "" {
			children[o.LastIntTransId] = append(children[o.LastIntTransId], o)
		}
	}
	chain, frontier := []*Info{head}, []string{head.IntTransId}
	seen := map[string]bool{head.IntTransId: true}
	for len(frontier) > 0 {
		var next []string
		for _, id := range frontier {
			for _, c := range children[id] {
				if !seen[c.IntTransId] {
					seen[c.IntTransId] = true
					chain = append(chain, c)
					next = append(next, c.IntTransId)
				}
			}
		}
		frontier = next
	}
	return chain
}

// list reads the player's cached orders, newest first. Redis only: these questions are about a round in
// play, which the cache still holds.
func (s *Store) list(ctx context.Context, userID string) ([]*Info, error) {
	if userID == "" {
		return nil, errors.New("userID is required")
	}
	vals, err := s.rds.LrangeCtx(ctx, ordersKey(userID), 0, -1)
	if err != nil {
		return nil, err
	}
	out := make([]*Info, 0, len(vals))
	for _, v := range vals {
		var o Info
		if json.Unmarshal([]byte(v), &o) == nil {
			out = append(out, &o)
		}
	}
	return out, nil
}

// OpenBets: see the package function of the same name.
func (s *Store) OpenBets(ctx context.Context, userID, roundID string) ([]*Info, error) {
	if roundID == "" {
		return nil, nil
	}
	all, err := s.list(ctx, userID)
	if err != nil {
		return nil, err
	}
	return OpenBets(all, roundID), nil
}

// FirstByRoundID is the round's earliest record: from Redis, else (the list has expired) the newest audit
// row of the round, which is what a retried settle needs to find the bet it closes.
// ponytail: the audit fallback returns the newest row, not the earliest; add FindFirstByRoundID if that matters.
func (s *Store) FirstByRoundID(ctx context.Context, userID, roundID string) (*Info, error) {
	if roundID == "" {
		return nil, errors.New("round id is required")
	}
	all, err := s.list(ctx, userID)
	if err == nil {
		var first *Info
		for _, o := range all {
			if o.RoundID == roundID && (first == nil || o.CreateTime.Before(first.CreateTime)) {
				first = o
			}
		}
		if first != nil {
			return first, nil
		}
	}
	return s.LastByRoundID(ctx, userID, roundID)
}

// List is the player's cached orders, newest first.
func (s *Store) List(ctx context.Context, userID string) ([]*Info, error) { return s.list(ctx, userID) }

// Marker finds a cached record by its transaction id in Redis only. Unlike ByTransID it never falls back to
// the audit table, which keeps every row for good: a record removed with Remove must stay gone.
func (s *Store) Marker(ctx context.Context, userID, transID string) (*Info, error) {
	all, err := s.list(ctx, userID)
	if err != nil {
		return nil, err
	}
	for _, o := range all {
		if o.TransId == transID {
			return o, nil
		}
	}
	return nil, nil
}

// Remove deletes every cached record with the transaction id from the player's Redis list. The audit
// table is left alone.
func (s *Store) Remove(ctx context.Context, userID, transID string) error {
	key := ordersKey(userID)
	vals, err := s.rds.LrangeCtx(ctx, key, 0, -1)
	if err != nil {
		return err
	}
	for _, v := range vals {
		var o Info
		if json.Unmarshal([]byte(v), &o) == nil && o.TransId == transID {
			if _, err := s.rds.LremCtx(ctx, key, 0, v); err != nil {
				return err
			}
		}
	}
	return nil
}

// Update rewrites the cached record that has o.TransId in place (an amount raised, say). Only the Redis copy
// changes; a missing record is not an error.
func (s *Store) Update(ctx context.Context, o *Info) error {
	key := ordersKey(o.UserID)
	vals, err := s.rds.LrangeCtx(ctx, key, 0, -1)
	if err != nil {
		return err
	}
	for i, v := range vals {
		var c Info
		if json.Unmarshal([]byte(v), &c) != nil || c.TransId != o.TransId {
			continue
		}
		o.UpdateTime = time.Now()
		data, err := json.Marshal(o)
		if err != nil {
			return err
		}
		return s.rds.PipelinedCtx(ctx, func(p redis.Pipeliner) error { p.LSet(ctx, key, int64(i), data); return nil })
	}
	return nil
}

// RoundBets are the player's bet records of a round, oldest first: from Redis, else (the list has expired,
// as a sports round spanning days can) from the audit table, copied back into Redis.
func (s *Store) RoundBets(ctx context.Context, userID, roundID string) ([]*Info, error) {
	all, err := s.list(ctx, userID)
	if err != nil {
		return nil, err
	}
	var out []*Info
	for i := len(all) - 1; i >= 0; i-- {
		if all[i].RoundID == roundID && all[i].TransType == "bet" {
			out = append(out, all[i])
		}
	}
	if len(out) > 0 {
		return out, nil
	}
	rows, err := s.track.GameOrderTrack.Query().
		Where(gameordertrack.UserID(userID), gameordertrack.RoundID(roundID), gameordertrack.TransType("bet")).
		Order(vendordb.Asc(gameordertrack.FieldCreateAt, gameordertrack.FieldID)).
		All(ctx)
	if err != nil {
		logx.WithContext(ctx).Errorf("[orders] db fallback failed u=%s round=%s: %v", userID, roundID, err)
		return nil, nil
	}
	for _, r := range rows {
		o := fromTrack(r)
		if err := s.Add(ctx, o); err != nil {
			logx.WithContext(ctx).Errorf("[orders] redis back-fill failed u=%s trans=%s: %v", userID, o.TransId, err)
		}
		out = append(out, o)
	}
	return out, nil
}
