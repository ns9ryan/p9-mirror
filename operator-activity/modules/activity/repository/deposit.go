package repository

import (
	"context"
	"fmt"

	"oa.98ent.com/p9/operator-activity/modules/activity/types"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/pb/crmrpc/memberdepositorderpb"
)

// CountDepositOrders 统计用户充值订单数量
func (r *Repository) CountDepositOrders(userID int64) (int64, error) {
	// TODO: 实现统计用户充值订单数量
	return 0, nil
}

// 统计审核通过充值金额
func (r *Repository) SumDeposits(ctx context.Context, memberID int64, window types.TimeWindow) (int64, int64, error) {
	if r.depositRpc == nil {
		return 0, 0, fmt.Errorf("depositRpc is nil")
	}
	req := &memberdepositorderpb.GetMemberDepositStatReq{
		MemberId:  memberID,
		TimeStart: window.Start.Unix(),
		TimeEnd:   window.End.Unix(),
	}
	resp, err := r.depositRpc.GetMemberDepositStat(ctx, req)
	if err != nil {
		return 0, 0, err
	}
	return resp.DepositCount, resp.DepositAmount, nil
}
