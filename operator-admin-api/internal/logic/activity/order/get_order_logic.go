package order

import (
	"context"

	"oa.98ent.com/p9/common/i18n"
	"oa.98ent.com/p9/operator-activity/pb/operatoractivityrpc/activitypb"
	"oa.98ent.com/p9/operator-admin-api/internal/svc"
	"oa.98ent.com/p9/operator-admin-api/internal/types"

	"github.com/zeromicro/go-zero/core/logx"
)

type GetOrderLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

// NewGetOrderLogic 活动订单详情
func NewGetOrderLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetOrderLogic {
	return &GetOrderLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *GetOrderLogic) GetOrder(req *types.GetActivityOrderReq) (resp *types.GetActivityOrderResp, err error) {
	rpcResp, err := l.svcCtx.ActivityRpc.GetOrder(l.ctx, &activitypb.GetActivityOrderReq{
		OrderNo: req.OrderNo,
		Lang:    i18n.Lang(l.ctx, nil),
	})
	if err != nil {
		return nil, err
	}
	return &types.GetActivityOrderResp{
		Order: toActivityOrderDetail(rpcResp.GetOrder()),
	}, nil
}
