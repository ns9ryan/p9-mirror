package gamehomepagelayoutservicelogic

import (
	"context"

	"github.com/zeromicro/go-zero/core/logx"
	"oa.98ent.com/p9/common/audit"
	"oa.98ent.com/p9/operator-game/rpc/internal/logic"
	"oa.98ent.com/p9/operator-game/rpc/internal/svc"
	"oa.98ent.com/p9/operator-game/rpc/internal/utils"
	"oa.98ent.com/p9/operator-game/rpc/pb/operator_game"
)

type UpdateGameHomepageLayoutLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewUpdateGameHomepageLayoutLogic(ctx context.Context, svcCtx *svc.ServiceContext) *UpdateGameHomepageLayoutLogic {
	return &UpdateGameHomepageLayoutLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// 更新首页版面
func (l *UpdateGameHomepageLayoutLogic) UpdateGameHomepageLayout(in *operator_game.UpdateGameHomepageLayoutRequest) (_ *operator_game.UpdateGameHomepageLayoutResp, err error) {
	if l.svcCtx == nil || l.svcCtx.DAOManager == nil {
		l.Errorf("[RPC UpdateGameHomepageLayout] DAO Manager not available")
		return &operator_game.UpdateGameHomepageLayoutResp{
			Code:    500,
			Message: "DAO Manager not available",
		}, nil
	}

	// 查询原始数据
	originalGHL, err := l.svcCtx.DAOManager.GameHomepageLayout.GetGameHomepageLayoutByID(l.ctx, in.Id)
	if err != nil {
		l.Errorf("[RPC UpdateGameHomepageLayout] get original layout failed: %v", err)
		return &operator_game.UpdateGameHomepageLayoutResp{
			Code:    500,
			Message: "failed to get game homepage layout: " + err.Error(),
		}, nil
	}

	// 创建 snapshot，使用 Code 作为 TargetID
	snapshot := &logic.GameOperationSnapshot{TargetID: originalGHL.Code}
	defer audit.Change(l.ctx, l.svcCtx.LogCenterRpc, "game.homepage-layout.update", &err, func(error) audit.Operation {
		return snapshot.Operation("game-homepage-layout", err)
	})()

	// 记录修改前的值（只在值实际变化时记录）
	snapshot.Before = map[string]any{}
	if in.Status > 0 && in.Status != int32(originalGHL.Status) {
		snapshot.Before["status"] = originalGHL.Status
	}
	if in.Sections != nil && !utils.EqualJSON(in.Sections, originalGHL.Sections) {
		snapshot.Before["sections"] = originalGHL.Sections
	}

	ghl, err := l.svcCtx.DAOManager.GameHomepageLayout.UpdateGameHomepageLayout(l.ctx, in.Id, int64(in.Status), in.Sections)
	if err != nil {
		l.Errorf("[RPC UpdateGameHomepageLayout] update failed: %v", err)
		return &operator_game.UpdateGameHomepageLayoutResp{
			Code:    500,
			Message: "failed to update game homepage layout: " + err.Error(),
		}, nil
	}

	// 记录修改后的值，字段要与Before一致
	snapshot.After = map[string]any{}
	if in.Status > 0 && in.Status != int32(originalGHL.Status) {
		snapshot.After["status"] = ghl.Status
	}
	if in.Sections != nil && !utils.EqualJSON(in.Sections, originalGHL.Sections) {
		snapshot.After["sections"] = ghl.Sections
	}

	return &operator_game.UpdateGameHomepageLayoutResp{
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
