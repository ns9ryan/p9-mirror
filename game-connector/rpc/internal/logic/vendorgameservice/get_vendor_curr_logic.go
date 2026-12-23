package vendorgameservicelogic

import (
	"context"

	"oa.98ent.com/p9/game-connector/rpc/internal/svc"
	"oa.98ent.com/p9/game-connector/rpc/pb/vendorgame"

	"github.com/zeromicro/go-zero/core/logx"
)

type GetVendorCurrLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewGetVendorCurrLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetVendorCurrLogic {
	return &GetVendorCurrLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// GetVendorCurr 获取货币代码
func (l *GetVendorCurrLogic) GetVendorCurr(in *vendorgame.GetVendorCurrRequest) (*vendorgame.GetVendorCurrResponse, error) {
	return l.svcCtx.HQSync.GetVendorCurr(l.ctx, in), nil
}
