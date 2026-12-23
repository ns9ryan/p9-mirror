package task

import (
	"context"
	"time"

	"oa.98ent.com/p9/node-dispatch/rpc/ent"
	"oa.98ent.com/p9/node-dispatch/rpc/ent/node"
	"oa.98ent.com/p9/node-dispatch/rpc/ent/operatornode"
)

// noticeNode 按原分站节点关系读取启用节点，下发及接收回执均核对当前归属。
func (s *Service) noticeNode(ctx context.Context, operatorCode string) (*ent.Node, error) {
	return s.db.Node.Query().
		Where(node.StatusEQ(1), node.HasOperatorNodesWith(operatornode.OperatorCodeEQ(operatorCode))).
		Only(ctx)
}

// noticeRetry 过期且已经发出的通知保留待确认，每5分钟按原编号核对；不猜测是否保存。
func noticeRetry(expiresAt *time.Time, delay time.Duration, reason string) (time.Time, string) {
	now := time.Now().UTC() // 本次安排重试的UTC时刻，返回值用于next_attempt_at。
	if expiresAt != nil && !expiresAt.After(now) {
		delay = 5 * time.Minute
		reason = "通知已过期，分站保存结果待确认，降低频率核对"
	}
	if delay <= 0 || delay > 5*time.Minute {
		delay = 5 * time.Minute // 原退避上限不变。
	}
	return now.Add(delay), reason
}
