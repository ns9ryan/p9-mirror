package authority

import (
	"context"

	"oa.98ent.com/p9/core/api/internal/convert"
	"oa.98ent.com/p9/core/api/internal/svc"
	"oa.98ent.com/p9/core/api/internal/types"
	"oa.98ent.com/p9/core/rpc/coreclient"

	"github.com/zeromicro/go-zero/core/logx"
)

type GetMenuAPIsLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewGetMenuAPIsLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetMenuAPIsLogic {
	return &GetMenuAPIsLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *GetMenuAPIsLogic) GetMenuAPIs(req *types.GetMenuAPIsReq) (resp []types.MenuAPIItem, err error) {
	out, err := l.svcCtx.Core.GetMenuAPIs(l.ctx, &coreclient.GetMenuAPIsReq{MenuIds: req.MenuIds})
	if err != nil {
		return nil, err
	}
	return convert.MenuAPIItems(l.ctx, l.svcCtx.Config.GetI18nCode(), out.GetList()), nil
}
