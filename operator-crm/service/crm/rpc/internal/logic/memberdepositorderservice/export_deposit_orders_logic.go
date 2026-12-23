package memberdepositorderservicelogic

import (
	"context"

	"github.com/zeromicro/go-zero/core/logx"
	"oa.98ent.com/p9/common/audit"
	"oa.98ent.com/p9/common/xerr"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/internal/svc"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/pb/crmrpc/memberdepositorderpb"
)

type ExportDepositOrdersLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewExportDepositOrdersLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ExportDepositOrdersLogic {
	return &ExportDepositOrdersLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// group: member_deposit_order 存款订单导出
func (l *ExportDepositOrdersLogic) ExportDepositOrders(in *memberdepositorderpb.ExportDepositOrdersReq) (resp *memberdepositorderpb.ExportDepositOrdersResp, err error) {
	if in == nil {
		in = &memberdepositorderpb.ExportDepositOrdersReq{}
	}

	defer audit.Change(l.ctx, l.svcCtx.LogCenterRpc, "member.deposit-order.export", &err, func(error) audit.Operation {
		op := audit.Operation{}
		if err == nil && resp != nil {
			op.After = map[string]any{
				"exportedCount": resp.Rows,
			}
		}
		return op
	})()

	resp, err = l.svcCtx.Finance.ExportDepositOrders(l.ctx, in)
	if err != nil {
		return nil, xerr.RpcErr(err)
	}
	return resp, nil
}
