package memberdepositorderservicelogic

import (
	"context"

	"oa.98ent.com/p9/common/xerr"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/internal/i18n"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/internal/svc"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/pb/crmrpc/memberdepositorderpb"

	"github.com/zeromicro/go-zero/core/logx"
)

type RejectMemberDepositOrderLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewRejectMemberDepositOrderLogic(ctx context.Context, svcCtx *svc.ServiceContext) *RejectMemberDepositOrderLogic {
	return &RejectMemberDepositOrderLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// group: member_deposit_order 审核拒绝
func (l *RejectMemberDepositOrderLogic) RejectMemberDepositOrder(in *memberdepositorderpb.RejectMemberDepositOrderReq) (*memberdepositorderpb.RejectMemberDepositOrderResp, error) {
	if in == nil || in.OrderId <= 0 {
		return nil, xerr.BadRequest(i18n.InvalidParam)
	}
	resp, err := l.svcCtx.Finance.RejectMemberDepositOrder(l.ctx, in)
	if err != nil {
		return nil, xerr.RpcErr(err)
	}
	return resp, nil
}
