package member

import (
	"context"
	"fmt"

	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/operator-crm/ent"
	entmember "oa.98ent.com/p9/operator-crm/ent/member"
)

// GetCodesByIDs 根据会员ID批量查询会员编号
func (s *Service) GetCodesByIDs(ctx context.Context, memberIDs []int64) ([]*ent.Member, error) {
	operatorCode := ctxdata.OperatorCodeFromCtx(ctx)
	if operatorCode == "" {
		return nil, fmt.Errorf("missing operator scope")
	}
	if len(memberIDs) == 0 {
		return []*ent.Member{}, nil
	}

	members, err := s.db.Member.Query().
		Where(
			entmember.OperatorCodeEQ(operatorCode), // 所属厅业务编码
			entmember.IDIn(memberIDs...),           // 会员自增ID
		).
		Select(
			entmember.FieldID,   // 会员自增ID
			entmember.FieldCode, // 会员对外编号, 12位数字
		).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("批量查询会员编号失败: %w", err)
	}

	return members, nil
}
