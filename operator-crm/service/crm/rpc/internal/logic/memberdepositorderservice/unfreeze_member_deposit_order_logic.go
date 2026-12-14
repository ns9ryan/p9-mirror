package memberdepositorderservicelogic

import (
	"context"

	"oa.98ent.com/p9/common/xerr"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/internal/i18n"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/internal/svc"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/pb/crmrpc/memberdepositorderpb"

	"github.com/zeromicro/go-zero/core/logx"
)

type UnfreezeMemberDepositOrderLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewUnfreezeMemberDepositOrderLogic(ctx context.Context, svcCtx *svc.ServiceContext) *UnfreezeMemberDepositOrderLogic {
	return &UnfreezeMemberDepositOrderLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// group: member_deposit_order 解冻订单
func (l *UnfreezeMemberDepositOrderLogic) UnfreezeMemberDepositOrder(in *memberdepositorderpb.UnfreezeMemberDepositOrderReq) (*memberdepositorderpb.UnfreezeMemberDepositOrderResp, error) {
	if in == nil || in.OrderId <= 0 {
		return nil, xerr.BadRequest(i18n.InvalidParam)
	}
	resp, err := l.svcCtx.Finance.UnfreezeMemberDepositOrder(l.ctx, in)
	if err != nil {
		return nil, xerr.RpcErr(err)
	}
	return resp, nil
}
