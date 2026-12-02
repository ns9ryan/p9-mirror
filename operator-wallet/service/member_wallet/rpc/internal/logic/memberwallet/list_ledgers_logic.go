package memberwalletlogic

import (
	"context"

	"oa.98ent.com/p9/operator-wallet/service/member_wallet/rpc/internal/svc"
	"oa.98ent.com/p9/operator-wallet/service/member_wallet/rpc/pb/memberwalletrpc/ledgerpb"

	"github.com/zeromicro/go-zero/core/logx"
)

type ListLedgersLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewListLedgersLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ListLedgersLogic {
	return &ListLedgersLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// 查询会员钱包资金流水列表
func (l *ListLedgersLogic) ListLedgers(in *ledgerpb.ListLedgersRequest) (*ledgerpb.ListLedgersResponse, error) {
	// todo: add your logic here and delete this line

	return &ledgerpb.ListLedgersResponse{}, nil
}
