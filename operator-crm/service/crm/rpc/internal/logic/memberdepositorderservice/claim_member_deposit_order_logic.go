package memberdepositorderservicelogic

import (
	"context"

	"oa.98ent.com/p9/common/xerr"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/internal/i18n"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/internal/svc"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/pb/crmrpc/memberdepositorderpb"

	"github.com/zeromicro/go-zero/core/logx"
)

type ClaimMemberDepositOrderLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewClaimMemberDepositOrderLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ClaimMemberDepositOrderLogic {
	return &ClaimMemberDepositOrderLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// group: member_deposit_order 领取审核
func (l *ClaimMemberDepositOrderLogic) ClaimMemberDepositOrder(in *memberdepositorderpb.ClaimMemberDepositOrderReq) (*memberdepositorderpb.ClaimMemberDepositOrderResp, error) {
	if in == nil || in.OrderId <= 0 {
		return nil, xerr.BadRequest(i18n.InvalidParam)
	}
	resp, err := l.svcCtx.Finance.ClaimMemberDepositOrder(l.ctx, in.OrderId)
	if err != nil {
		return nil, xerr.RpcErr(err)
	}
	return resp, nil
}
