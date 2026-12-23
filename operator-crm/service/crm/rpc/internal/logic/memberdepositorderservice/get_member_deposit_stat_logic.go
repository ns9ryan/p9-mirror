package memberdepositorderservicelogic

import (
	"context"

	"github.com/zeromicro/go-zero/core/logx"
	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/common/xerr"
	"oa.98ent.com/p9/operator-crm/ent"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/internal/i18n"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/internal/svc"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/pb/crmrpc/memberdepositorderpb"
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

	amount, count, err := l.svcCtx.Finance.GetMemberDepositSummary(l.ctx, memberID, in.TimeStart, in.TimeEnd)
	if err != nil {
		return nil, xerr.RpcErr(err)
	}
	return &memberdepositorderpb.GetMemberDepositStatResp{
		DepositAmount: amount,
		DepositCount:  count,
	}, nil
}
