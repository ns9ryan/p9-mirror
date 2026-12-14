package member

import (
	"context"

	"oa.98ent.com/p9/operator-crm/ent"
	"oa.98ent.com/p9/operator-crm/ent/member"
)

// CountByAgentIDTx 在事务内查询代理的会员数
func (s *Service) CountByAgentIDTx(ctx context.Context, tx *ent.Tx, agentID int64) (int64, error) {
	count, err := tx.Member.Query().Where(member.AgentIDEQ(agentID)).Count(ctx)
	if err != nil {
		return 0, err
	}
	return int64(count), nil
}

// RegisterIPCountTx 在事务内查询特定IP的注册会员数
func (s *Service) RegisterIPCountTx(ctx context.Context, tx *ent.Tx, clientIP string) (int64, error) {
	count, err := tx.Member.Query().Where(member.RegisterIPEQ(clientIP)).Count(ctx)
	if err != nil {
		return 0, err
	}
	return int64(count), nil
}
