package awc

import (
	"context"
	"fmt"
	"time"

	"github.com/zeromicro/go-zero/core/stores/redis"
)

// pendingCancelTTL is how long a cancel waits for its bet or tip (the legacy value).
const pendingCancelTTL = 24 * time.Hour

// State is what the callbacks keep in the gateway's Redis between calls.
type State struct{ rds *redis.Redis }

func NewState(rds *redis.Redis) *State { return &State{rds: rds} }

// pendingCancelKey is the legacy key, so a cancel that one gateway parked is met by a bet the other receives.
// kind is "bet" or "tip": the two cancels must not collide.
func pendingCancelKey(kind, userID, transID string) string {
	return fmt.Sprintf("awc:pending_cancel:%s:%s:%s", kind, userID, transID)
}

// MarkPendingCancel remembers that a cancel (cancelBet, cancelTip) came before the bet or tip it cancels; AWC
// can send them out of order when it retries.
func (s *State) MarkPendingCancel(ctx context.Context, kind, userID, transID string) error {
	return s.rds.SetexCtx(ctx, pendingCancelKey(kind, userID, transID), "1", int(pendingCancelTTL.Seconds()))
}

// PopPendingCancel reports whether a cancel was waiting for transID, and clears it.
func (s *State) PopPendingCancel(ctx context.Context, kind, userID, transID string) bool {
	n, err := s.rds.DelCtx(ctx, pendingCancelKey(kind, userID, transID))
	return err == nil && n > 0
}
