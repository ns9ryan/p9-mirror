package memberdepositorderservicelogic

import (
	"context"
	"time"

	"oa.98ent.com/p9/common/xerr"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/internal/i18n"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/internal/svc"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/pb/crmrpc/memberdepositorderpb"

	"github.com/zeromicro/go-zero/core/logx"
)

type GetMemberTodayDepositLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewGetMemberTodayDepositLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetMemberTodayDepositLogic {
	return &GetMemberTodayDepositLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// group: member_deposit_order 获取会员今日累计有效充值金额
func (l *GetMemberTodayDepositLogic) GetMemberTodayDeposit(in *memberdepositorderpb.GetMemberTodayDepositReq) (*memberdepositorderpb.GetMemberTodayDepositResp, error) {
	if in == nil || in.MemberId <= 0 {
		return nil, xerr.BadRequest(i18n.InvalidParam)
	}
	now := time.Now().UTC()
	todayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	amount, count, err := l.svcCtx.Finance.GetMemberDepositSummary(l.ctx, in.MemberId, todayStart.Unix(), now.Unix())
	if err != nil {
		return nil, xerr.RpcErr(err)
	}
	return &memberdepositorderpb.GetMemberTodayDepositResp{
		TodayDepositAmount: amount,
		TodayDepositCount:  count,
	}, nil
}
