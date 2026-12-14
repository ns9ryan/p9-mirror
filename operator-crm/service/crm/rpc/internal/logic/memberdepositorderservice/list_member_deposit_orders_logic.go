package memberdepositorderservicelogic

import (
	"context"

	"oa.98ent.com/p9/common/xerr"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/internal/i18n"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/internal/svc"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/pb/crmrpc/memberdepositorderpb"

	"github.com/zeromicro/go-zero/core/logx"
)

type ListMemberDepositOrdersLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewListMemberDepositOrdersLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ListMemberDepositOrdersLogic {
	return &ListMemberDepositOrdersLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// group: member_deposit_order 存款订单列表
func (l *ListMemberDepositOrdersLogic) ListMemberDepositOrders(in *memberdepositorderpb.ListMemberDepositOrdersReq) (*memberdepositorderpb.ListMemberDepositOrdersResp, error) {
	if in == nil {
		return nil, xerr.BadRequest(i18n.InvalidParam)
	}
	resp, err := l.svcCtx.Finance.ListMemberDepositOrders(l.ctx, in)
	if err != nil {
		return nil, xerr.RpcErr(err)
	}
	return resp, nil
}
