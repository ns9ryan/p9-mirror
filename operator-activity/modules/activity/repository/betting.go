package repository

import (
	"context"
	"fmt"

	"oa.98ent.com/p9/operator-activity/modules/activity/types"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/pb/crmrpc/turnoverpb"
)

// 统计审核通过投注金额
func (r *Repository) SumBets(ctx context.Context, memberID int64, window types.TimeWindow) (int64, error) {
	if r.turnoverRpc == nil {
		return 0, fmt.Errorf("turnoverRpc is nil")
	}
	req := &turnoverpb.GetMemberTurnoverStatReq{
		MemberId:  memberID,
		TimeStart: window.Start.Unix(),
		TimeEnd:   window.End.Unix(),
	}
	resp, err := r.turnoverRpc.GetMemberTurnoverStat(ctx, req)
	if err != nil {
		return 0, err
	}
	return resp.TurnoverAmount, nil
}

// 统计审核通过投注数量
func (r *Repository) CountBets(ctx context.Context, memberID int64, window types.TimeWindow) (int64, error) {
	if r.turnoverRpc == nil {
		return 0, fmt.Errorf("turnoverRpc is nil")
	}
	req := &turnoverpb.GetMemberTurnoverStatReq{
		MemberId:  memberID,
		TimeStart: window.Start.Unix(),
		TimeEnd:   window.End.Unix(),
	}
	resp, err := r.turnoverRpc.GetMemberTurnoverStat(ctx, req)
	if err != nil {
		return 0, err
	}
	return resp.TurnoverCount, nil
}
