package memberdepositorderservicelogic

import (
	"context"
	"time"

	"github.com/zeromicro/go-zero/core/logx"
	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/common/xerr"
	"oa.98ent.com/p9/operator-crm/ent"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/internal/i18n"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/internal/svc"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/pb/crmrpc/memberdepositorderpb"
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
	if in == nil {
		return nil, xerr.BadRequest(i18n.InvalidParam)
	}
	if in.MemberId <= 0 && in.GetMemberCode() == "" {
		return nil, xerr.BadRequest(i18n.InvalidParam)
	}

	claim := ctxdata.ClaimsFromCtx(l.ctx)
	if claim == nil || claim.OperatorCode == "" {
		return nil, xerr.Unauthorized(i18n.Unauthorized)
	}

	var memberID int64
	if in.MemberId > 0 {
		m, err := l.svcCtx.Member.GetMemberByID(l.ctx, claim.OperatorCode, in.MemberId)
		if err != nil {
			if ent.IsNotFound(err) {
				return nil, xerr.EntNotFound(i18n.InvalidParam, err)
			}
			return nil, xerr.RpcErr(err)
		}
		memberID = m.ID
	} else {
		m, err := l.svcCtx.Member.GetMemberByCode(l.ctx, claim.OperatorCode, in.GetMemberCode())
		if err != nil {
			if ent.IsNotFound(err) {
				return nil, xerr.EntNotFound(i18n.InvalidParam, err)
			}
			return nil, xerr.RpcErr(err)
		}
		memberID = m.ID
	}

	now := time.Now().UTC()
	todayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	amount, count, err := l.svcCtx.Finance.GetMemberDepositSummary(l.ctx, memberID, todayStart.Unix(), now.Unix())
	if err != nil {
		return nil, xerr.RpcErr(err)
	}
	return &memberdepositorderpb.GetMemberTodayDepositResp{
		TodayDepositAmount: amount,
		TodayDepositCount:  count,
	}, nil
}
