package gamehomepagelayoutservicelogic

import (
	"context"

	"oa.98ent.com/p9/operator-game/rpc/internal/svc"
	"oa.98ent.com/p9/operator-game/rpc/pb/operator_game"

	"github.com/zeromicro/go-zero/core/logx"
)

type GetGameHomepageLayoutListLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewGetGameHomepageLayoutListLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetGameHomepageLayoutListLogic {
	return &GetGameHomepageLayoutListLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// 获取首页版面列表
func (l *GetGameHomepageLayoutListLogic) GetGameHomepageLayoutList(in *operator_game.GetGameHomepageLayoutListRequest) (*operator_game.GetGameHomepageLayoutListResp, error) {
	if l.svcCtx == nil || l.svcCtx.DAOManager == nil {
		l.Errorf("[RPC GetGameHomepageLayoutList] DAO Manager not available")
		return &operator_game.GetGameHomepageLayoutListResp{
			Code:    500,
			Message: "DAO Manager not available",
		}, nil
	}

	ghls, total, err := l.svcCtx.DAOManager.GameHomepageLayout.GetGameHomepageLayoutList(l.ctx, in)
	if err != nil {
		l.Errorf("[RPC GetGameHomepageLayoutList] query failed: %v", err)
		return &operator_game.GetGameHomepageLayoutListResp{
			Code:    500,
			Message: "failed to get game homepage layout list: " + err.Error(),
		}, nil
	}

	page, pageSize := in.Page, in.PageSize

	var items []*operator_game.GameHomepageLayoutInfo
	for _, ghl := range ghls {
		items = append(items, &operator_game.GameHomepageLayoutInfo{
			Id:        ghl.ID,
			Code:      ghl.Code,
			Status:    int32(ghl.Status),
			Sections:  ghl.Sections,
			UserCode:  ghl.UserCode,
			UserName:  ghl.UserName,
			CreatedAt: ghl.CreatedAt.UnixMilli(),
			UpdatedAt: ghl.UpdatedAt.UnixMilli(),
		})
	}

	return &operator_game.GetGameHomepageLayoutListResp{
		Code:     0,
		Message:  "ok",
		Items:    items,
		Total:    int64(total),
		Page:     page,
		PageSize: pageSize,
	}, nil
}
