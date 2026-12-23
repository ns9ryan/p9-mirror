package gamehomepagelayoutservicelogic

import (
	"context"
	"fmt"

	"oa.98ent.com/p9/platform-game/rpc/internal/constant"
	"oa.98ent.com/p9/platform-game/rpc/internal/logic"
	"oa.98ent.com/p9/platform-game/rpc/internal/svc"
	"oa.98ent.com/p9/platform-game/rpc/pb/platform_game"

	"github.com/zeromicro/go-zero/core/logx"
)

type GetGameHomepageLayoutLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewGetGameHomepageLayoutLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetGameHomepageLayoutLogic {
	return &GetGameHomepageLayoutLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// 获取单个游戏首页版面
func (l *GetGameHomepageLayoutLogic) GetGameHomepageLayout(in *platform_game.GetGameHomepageLayoutRequest) (*platform_game.GetGameHomepageLayoutResp, error) {
	l.Infof("[RPC GetGameHomepageLayout] received request: id=%d", in.GetId())

	if l.svcCtx == nil || l.svcCtx.DAOManager == nil {
		l.Errorf("[RPC GetGameHomepageLayout] DAO Manager not available")
		return &platform_game.GetGameHomepageLayoutResp{
			Code:    constant.CodeInternalError,
			Message: "DAO Manager not available",
		}, nil
	}

	layout, err := l.svcCtx.DAOManager.GameHomepageLayout.GetGameHomepageLayoutByID(l.ctx, in.GetId())
	if err != nil {
		l.Errorf("[RPC GetGameHomepageLayout] query failed: %v", err)
		return &platform_game.GetGameHomepageLayoutResp{
			Code:    constant.CodeInternalError,
			Message: fmt.Sprintf("failed to get game homepage layout: %v", err),
		}, nil
	}

	l.Infof("[RPC GetGameHomepageLayout] success: id=%d", layout.ID)
	return &platform_game.GetGameHomepageLayoutResp{
		Code:    constant.CodeSuccess,
		Message: "ok",
		Data:    logic.GameHomepageLayoutModelToProto(layout),
	}, nil
}
