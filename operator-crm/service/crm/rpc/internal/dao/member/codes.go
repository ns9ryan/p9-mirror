package member

import (
	"context"
	"fmt"

	"oa.98ent.com/p9/operator-crm/ent"
	entmember "oa.98ent.com/p9/operator-crm/ent/member"
)

// GetCodesByIDs 根据会员ID批量查询会员编号
func (s *Service) GetCodesByIDs(ctx context.Context, memberIDs []int64) ([]*ent.Member, error) {
	if len(memberIDs) == 0 {
		return []*ent.Member{}, nil
	}

	members, err := s.db.Member.Query().
		Where(entmember.IDIn(memberIDs...)).
		Select(
			entmember.FieldID,
			entmember.FieldCode,
		).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("批量查询会员编号失败: %w", err)
	}

	return members, nil
}
