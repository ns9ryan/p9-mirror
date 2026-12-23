package vendorgameservicelogic

import (
	"context"

	"oa.98ent.com/p9/game-connector/rpc/internal/svc"
	"oa.98ent.com/p9/game-connector/rpc/pb/vendorgame"

	"github.com/zeromicro/go-zero/core/logx"
)

type GetVendorLangLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewGetVendorLangLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetVendorLangLogic {
	return &GetVendorLangLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// GetVendorLang 获取语言代码
func (l *GetVendorLangLogic) GetVendorLang(in *vendorgame.GetVendorLangRequest) (*vendorgame.GetVendorLangResponse, error) {
	return l.svcCtx.HQSync.GetVendorLang(l.ctx, in), nil
}
