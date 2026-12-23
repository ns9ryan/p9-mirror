package authority

import (
	"context"

	"oa.98ent.com/p9/common/xerr"
	"oa.98ent.com/p9/core/rpc/internal/svc"
	"oa.98ent.com/p9/core/rpc/types/core"

	"github.com/zeromicro/go-zero/core/logx"
)

type GetMenuAPIsLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewGetMenuAPIsLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetMenuAPIsLogic {
	return &GetMenuAPIsLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

func (l *GetMenuAPIsLogic) GetMenuAPIs(in *core.GetMenuAPIsReq) (*core.GetMenuAPIsResp, error) {
	list, err := l.svcCtx.Deps.GetMenuAPIs(l.ctx, in.GetMenuIds())
	if err != nil {
		return nil, xerr.RpcErr(err)
	}
	out := make([]*core.MenuAPIItem, 0, len(list))
	for _, it := range list {
		out = append(out, &core.MenuAPIItem{Path: it.Path, Method: it.Method, Description: it.Description})
	}
	return &core.GetMenuAPIsResp{List: out}, nil
}
