package awc

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"oa.98ent.com/p9/game-connector/pkg/core/sweep"

	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/core/stores/redis"
)

// AWC's settle callback carries the valid turnover, but the confirm made while handling it can be lost. The callback therefore also
// stores the turnover by the bet's key and queues the bet; this source hands the queued bets to the runner, which confirms their
// valid bet (the settle itself is always the callback's).
const (
	// SweepInterval is how often the queue is drained.
	SweepInterval = 5 * time.Second

	// PendingKey and CursorKey are the legacy Redis keys; the cursor is unused (there is no report stream), the key only keeps the
	// queue's shape.
	PendingKey = "wallet:awc:vb_pending"
	CursorKey  = "wallet:awc:vb_cursor"

	storedBetTTLSeconds = 48 * 60 * 60
	scanBatch           = 500
)

// StoredBet is the valid-bet data a settle left for the sweeper.
type StoredBet struct {
	PlayerID    string  `json:"player_id"`
	RoundNo     string  `json:"round_no"`
	GameKey     string  `json:"game_key"`     // the composite "platform:gameType:gameCode" ven_key
	ValidAmount float64 `json:"valid_amount"` // yuan, as the settle's turnover came, passed on unchanged
}

func storedBetKey(orderKey string) string { return "wallet:awc:betdata:" + orderKey }

// StoreBet records the valid-bet data of a bet (48 hours).
func (s *State) StoreBet(ctx context.Context, orderKey string, b StoredBet) error {
	raw, err := json.Marshal(b)
	if err != nil {
		return err
	}
	return s.rds.SetexCtx(ctx, storedBetKey(orderKey), string(raw), storedBetTTLSeconds)
}

// Bet returns the stored valid-bet data; ok is false when there is none.
func (s *State) Bet(ctx context.Context, orderKey string) (*StoredBet, bool, error) {
	v, err := s.rds.GetCtx(ctx, storedBetKey(orderKey))
	if errors.Is(err, redis.Nil) || (err == nil && v == "") {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	var b StoredBet
	if err := json.Unmarshal([]byte(v), &b); err != nil {
		return nil, false, err
	}
	return &b, true, nil
}

// Source is a sweep.Source whose every answer is the queued bets that have valid-bet data, as settled bets that only need their
// valid turnover.
type Source struct {
	state *State
	q     *sweep.Queue
}

func NewSource(st *State, q *sweep.Queue) *Source { return &Source{state: st, q: q} }

func (s *Source) Name() string    { return "awc" }
func (s *Source) VenCode() string { return Code }

// Fetch lists the queued bets, oldest first. The cursor means nothing here and is returned as it came.
func (s *Source) Fetch(ctx context.Context, cursor int64) ([]sweep.Round, int64, error) {
	queued, err := s.q.Stale(ctx, time.Now().UnixMilli(), scanBatch)
	if err != nil {
		return nil, cursor, err
	}
	var rounds []sweep.Round
	for _, p := range queued {
		stored, ok, err := s.state.Bet(ctx, p.BetNo)
		if err != nil {
			logx.WithContext(ctx).Infof("[sweep|awc|u=%s|k=%s] reading the stored bet failed: %v", p.PlayerID, p.BetNo, err)
			continue
		}
		if !ok {
			continue
		}
		valid := stored.ValidAmount
		rounds = append(rounds, sweep.Round{
			PlayerID: p.PlayerID, RoundNo: stored.RoundNo, GameKey: stored.GameKey,
			Items: []sweep.Item{{BetNo: p.BetNo, Outcome: sweep.Won, Valid: &valid, ValidOnly: true}},
		})
	}
	return rounds, cursor, nil
}
