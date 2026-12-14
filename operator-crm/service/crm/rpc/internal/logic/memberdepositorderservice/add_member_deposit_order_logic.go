package memberdepositorderservicelogic

import (
	"context"

	"oa.98ent.com/p9/common/xerr"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/internal/i18n"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/internal/svc"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/pb/crmrpc/memberdepositorderpb"

	"github.com/zeromicro/go-zero/core/logx"
)

type AddMemberDepositOrderLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewAddMemberDepositOrderLogic(ctx context.Context, svcCtx *svc.ServiceContext) *AddMemberDepositOrderLogic {
	return &AddMemberDepositOrderLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// group: member_deposit_order 添加人工存款订单
func (l *AddMemberDepositOrderLogic) AddMemberDepositOrder(in *memberdepositorderpb.AddMemberDepositOrderReq) (*memberdepositorderpb.AddMemberDepositOrderResp, error) {
	if in == nil {
		return nil, xerr.BadRequest(i18n.InvalidParam)
	}
	// deposit_type 必填，仅允许 1 加密货币 / 2 人工入账
	if in.DepositType < 1 || in.DepositType > 2 {
		return nil, xerr.BadRequest(i18n.DepositTypeInvalid)
	}
	if in.MemberId <= 0 {
		return nil, xerr.BadRequest(i18n.InvalidParam)
	}
	if in.DepositAmount <= 0 {
		return nil, xerr.BadRequest(i18n.InvalidParam)
	}
	if in.DepositCurrency == "" {
		return nil, xerr.BadRequest(i18n.InvalidParam)
	}
	if in.CurrencyFactor <= 0 {
		return nil, xerr.BadRequest(i18n.InvalidParam)
	}
	if in.RolloverMultiplier < 0 {
		return nil, xerr.BadRequest(i18n.InvalidParam)
	}
	// bonus_rate 单位为百分比×100，0~10000 对应 0%~100%
	if in.BonusRate < 0 || in.BonusRate > 10000 {
		return nil, xerr.BadRequest(i18n.InvalidParam)
	}

	resp, err := l.svcCtx.Finance.AddMemberDepositOrder(l.ctx, in)
	if err != nil {
		return nil, xerr.RpcErr(err)
	}
	return resp, nil
}
