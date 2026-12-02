// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package deposit_order

import (
	"context"
	"math"
	"oa.98ent.com/p9/operator-admin-api/internal/constants"
	finance "oa.98ent.com/p9/operator-admin-api/internal/logic/finance"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/pb/crmrpc/memberdepositorderpb"

	"oa.98ent.com/p9/operator-admin-api/internal/svc"
	"oa.98ent.com/p9/operator-admin-api/internal/types"

	"github.com/zeromicro/go-zero/core/logx"
)

type AddMemberDepositOrderLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

// 添加人工存款订单
func NewAddMemberDepositOrderLogic(ctx context.Context, svcCtx *svc.ServiceContext) *AddMemberDepositOrderLogic {
	return &AddMemberDepositOrderLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *AddMemberDepositOrderLogic) AddMemberDepositOrder(req *types.AddMemberDepositOrderReq) (*types.AddMemberDepositOrderResp, error) {
	// 读取结算货币编码及换算倍率，传递给 RPC（倍率由 RPC 层用于内部计算，API 层不再换算金额）。
	depositCurrency, amountFactor, err := finance.GetSiteCurrency(l.ctx, l.svcCtx)
	if err != nil {
		return nil, err
	}

	rpcResp, err := l.svcCtx.MemberDepositOrderRpc.AddMemberDepositOrder(l.ctx, &memberdepositorderpb.AddMemberDepositOrderReq{
		MemberId:           req.MemberId,
		DepositAmount:      int64(math.Round(req.DepositAmount)),
		RolloverMultiplier: req.RolloverMultiplier,
		BonusRate:          req.BonusRate,
		DepositType:        constants.DepositTypeManual,
		DepositCurrency:    depositCurrency,
		CurrencyFactor:     amountFactor,
	})
	if err != nil {
		return nil, err
	}
	return &types.AddMemberDepositOrderResp{
		Id: rpcResp.GetId(),
	}, nil
}
