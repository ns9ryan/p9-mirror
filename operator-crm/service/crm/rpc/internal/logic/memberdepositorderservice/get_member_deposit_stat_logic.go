package memberdepositorderservicelogic

import (
	"context"

	"oa.98ent.com/p9/common/xerr"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/internal/i18n"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/internal/svc"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/pb/crmrpc/memberdepositorderpb"

	"github.com/zeromicro/go-zero/core/logx"
)

type GetMemberDepositStatLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewGetMemberDepositStatLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetMemberDepositStatLogic {
	return &GetMemberDepositStatLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// group: member_deposit_order 按时间范围统计会员充值金额和次数
func (l *GetMemberDepositStatLogic) GetMemberDepositStat(in *memberdepositorderpb.GetMemberDepositStatReq) (*memberdepositorderpb.GetMemberDepositStatResp, error) {
	if in == nil || in.MemberId <= 0 {
		return nil, xerr.BadRequest(i18n.InvalidParam)
	}
	amount, count, err := l.svcCtx.Finance.GetMemberDepositSummary(l.ctx, in.MemberId, in.TimeStart, in.TimeEnd)
	if err != nil {
		return nil, xerr.RpcErr(err)
	}
	return &memberdepositorderpb.GetMemberDepositStatResp{
		DepositAmount: amount,
		DepositCount:  count,
	}, nil
}
