package order

import (
	"context"

	"oa.98ent.com/p9/operator-activity/pb/operatoractivityrpc/activitypb"
	"oa.98ent.com/p9/operator-admin-api/internal/svc"
	"oa.98ent.com/p9/operator-admin-api/internal/types"

	"github.com/zeromicro/go-zero/core/logx"
)

type ClaimOrderLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

// NewClaimOrderLogic 领取活动奖励
func NewClaimOrderLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ClaimOrderLogic {
	return &ClaimOrderLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *ClaimOrderLogic) ClaimOrder(req *types.ClaimActivityOrderReq) (resp *types.ClaimActivityOrderResp, err error) {
	rpcResp, err := l.svcCtx.ActivityRpc.ClaimOrder(l.ctx, &activitypb.ClaimActivityOrderReq{
		OrderNo:    req.OrderNo,
		MemberCode: req.MemberCode,
	})
	if err != nil {
		return nil, err
	}
	return &types.ClaimActivityOrderResp{OrderNo: rpcResp.GetOrderNo()}, nil
}
