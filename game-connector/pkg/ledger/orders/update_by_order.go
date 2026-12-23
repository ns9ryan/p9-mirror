package orders

import (
	"context"
	"encoding/json"
	"time"

	"github.com/zeromicro/go-zero/core/stores/redis"
)

// UpdateStatusByOrderID rewrites the status and resulting balance of the newest cached record with the order id (a sweeper settled it
// later; the legacy UpdateUserOrderInCache keyed by order id). Only the Redis copy changes; a missing record is not an error.
func (s *Store) UpdateStatusByOrderID(ctx context.Context, userID, orderID string, status int, balanceNew int64) error {
	key := ordersKey(userID)
	vals, err := s.rds.LrangeCtx(ctx, key, 0, -1)
	if err != nil {
		return err
	}
	for i, v := range vals {
		var o Info
		if json.Unmarshal([]byte(v), &o) != nil || o.OrderID != orderID {
			continue
		}
		o.Status, o.BalanceNew, o.UpdateTime = status, balanceNew, time.Now()
		data, err := json.Marshal(&o)
		if err != nil {
			return err
		}
		return s.rds.PipelinedCtx(ctx, func(p redis.Pipeliner) error { p.LSet(ctx, key, int64(i), data); return nil })
	}
	return nil
}
