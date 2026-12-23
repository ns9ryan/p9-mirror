package gamehomepagelayoutservicelogic

import (
	"context"

	"oa.98ent.com/p9/operator-game/rpc/internal/svc"
	"oa.98ent.com/p9/operator-game/rpc/pb/operator_game"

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

// 获取单个首页版面
func (l *GetGameHomepageLayoutLogic) GetGameHomepageLayout(in *operator_game.GetGameHomepageLayoutRequest) (*operator_game.GetGameHomepageLayoutResp, error) {
	if l.svcCtx == nil || l.svcCtx.DAOManager == nil {
		l.Errorf("[RPC GetGameHomepageLayout] DAO Manager not available")
		return &operator_game.GetGameHomepageLayoutResp{
			Code:    500,
			Message: "DAO Manager not available",
		}, nil
	}

	ghl, err := l.svcCtx.DAOManager.GameHomepageLayout.GetGameHomepageLayoutByID(l.ctx, in.Id)
	if err != nil {
		l.Errorf("[RPC GetGameHomepageLayout] query failed: %v", err)
		return &operator_game.GetGameHomepageLayoutResp{
			Code:    500,
			Message: "failed to get game homepage layout: " + err.Error(),
		}, nil
	}

	return &operator_game.GetGameHomepageLayoutResp{
		Code:    0,
		Message: "ok",
		Data: &operator_game.GameHomepageLayoutInfo{
			Id:        ghl.ID,
			Code:      ghl.Code,
			Status:    int32(ghl.Status),
			Sections:  ghl.Sections,
			UserCode:  ghl.UserCode,
			UserName:  ghl.UserName,
			CreatedAt: ghl.CreatedAt.UnixMilli(),
			UpdatedAt: ghl.UpdatedAt.UnixMilli(),
		},
	}, nil
}
