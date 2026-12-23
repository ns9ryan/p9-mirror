package orders

import (
	"context"
	"encoding/json"
)

// RemoveByOrderID deletes every cached record with the order id from the player's Redis list (the legacy RemoveUserOrderFromCache).
// The audit table is left alone.
func (s *Store) RemoveByOrderID(ctx context.Context, userID, orderID string) error {
	key := ordersKey(userID)
	vals, err := s.rds.LrangeCtx(ctx, key, 0, -1)
	if err != nil {
		return err
	}
	for _, v := range vals {
		var o Info
		if json.Unmarshal([]byte(v), &o) == nil && o.OrderID == orderID {
			if _, err := s.rds.LremCtx(ctx, key, 0, v); err != nil {
				return err
			}
		}
	}
	return nil
}
