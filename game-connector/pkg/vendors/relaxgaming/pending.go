package relaxgaming

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"oa.98ent.com/p9/game-connector/pkg/core/sweep"

	"github.com/zeromicro/go-zero/core/stores/redis"
)

// QueueName is the name of the queue of bets waiting for their result (wallet:relaxgaming:settle:pending, the legacy key).
const QueueName = "relaxgaming"

// PendingBet is everything the sweeper needs to settle or cancel a bet without the order cache. A bet is queued when DCS
// wager succeeds and leaves the queue once it is confirmed valid (endWager), cancelled (cancelWager) or rolled back
// (cancelEndWager); whatever is left is a stuck bet. The JSON is the legacy one.
type PendingBet struct {
	PlayerID string  `json:"player_id"`
	WagerID  string  `json:"wager_id"`
	RoundID  string  `json:"round_id"`
	GameID   string  `json:"game_id"`
	Currency string  `json:"currency"`
	Stake    float64 `json:"stake"`
}

// Pending is the queue of the bets (player|wager_id, scored by the time they were queued) plus the data of each, kept under
// relaxgaming:pending:data:<player>:<wager_id> as the legacy gateway kept it.
type Pending struct {
	rds *redis.Redis
	q   *sweep.Queue
}

func NewPending(rds *redis.Redis, q *sweep.Queue) *Pending { return &Pending{rds: rds, q: q} }

func dataKey(playerID, wagerID string) string {
	return fmt.Sprintf("relaxgaming:pending:data:%s:%s", playerID, wagerID)
}

// Enqueue adds a bet. A bet already queued keeps its enqueue time and its data.
func (p *Pending) Enqueue(ctx context.Context, bet PendingBet) error {
	if bet.PlayerID == "" || bet.WagerID == "" {
		return errors.New("relaxgaming: playerID/wagerID must not be empty")
	}
	data, err := json.Marshal(bet)
	if err != nil {
		return fmt.Errorf("relaxgaming: marshal pending bet failed: %w", err)
	}
	if _, err := p.rds.SetnxCtx(ctx, dataKey(bet.PlayerID, bet.WagerID), string(data)); err != nil {
		return fmt.Errorf("relaxgaming: store pending bet failed: %w", err)
	}
	if err := p.q.Enqueue(ctx, bet.PlayerID, bet.WagerID); err != nil {
		return fmt.Errorf("relaxgaming: enqueue pending bet failed: %w", err)
	}
	return nil
}

// Dequeue removes a bet from the queue and deletes its data.
func (p *Pending) Dequeue(ctx context.Context, playerID, wagerID string) error {
	if err := p.q.Dequeue(ctx, playerID, wagerID); err != nil {
		return fmt.Errorf("relaxgaming: dequeue pending bet failed: %w", err)
	}
	if _, err := p.rds.DelCtx(ctx, dataKey(playerID, wagerID)); err != nil {
		return fmt.Errorf("relaxgaming: delete pending bet data failed: %w", err)
	}
	return nil
}

// Get reads a queued bet's data. It returns (nil, nil) when the bet is not queued.
func (p *Pending) Get(ctx context.Context, playerID, wagerID string) (*PendingBet, error) {
	raw, err := p.rds.GetCtx(ctx, dataKey(playerID, wagerID))
	if err != nil {
		return nil, fmt.Errorf("relaxgaming: read pending bet failed: %w", err)
	}
	if raw == "" {
		return nil, nil
	}
	var bet PendingBet
	if err := json.Unmarshal([]byte(raw), &bet); err != nil {
		return nil, fmt.Errorf("relaxgaming: decode pending bet failed: %w", err)
	}
	return &bet, nil
}

// Stale lists up to limit bets queued at or before olderThanMs, oldest first.
func (p *Pending) Stale(ctx context.Context, olderThanMs int64, limit int) ([]sweep.Pending, error) {
	return p.q.Stale(ctx, olderThanMs, limit)
}
