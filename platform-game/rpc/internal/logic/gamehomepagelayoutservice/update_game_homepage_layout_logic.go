package gamehomepagelayoutservicelogic

import (
	"context"
	"fmt"

	"oa.98ent.com/p9/common/audit"
	"oa.98ent.com/p9/platform-game/rpc/internal/constant"
	"oa.98ent.com/p9/platform-game/rpc/internal/logic"
	"oa.98ent.com/p9/platform-game/rpc/internal/svc"
	"oa.98ent.com/p9/platform-game/rpc/internal/utils"
	"oa.98ent.com/p9/platform-game/rpc/pb/platform_game"

	"github.com/zeromicro/go-zero/core/logx"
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

// 更新游戏首页版面
func (l *UpdateGameHomepageLayoutLogic) UpdateGameHomepageLayout(in *platform_game.UpdateGameHomepageLayoutRequest) (_ *platform_game.UpdateGameHomepageLayoutResp, err error) {
	var snapshot *logic.GameOperationSnapshot
	defer func() {
		if snapshot != nil {
			audit.Change(l.ctx, l.svcCtx.LogCenterRpc, "game.homepage-layout.update", &err, func(error) audit.Operation {
				return snapshot.Operation("game-homepage-layout", err)
			})()
		}
	}()

	l.Infof("[RPC UpdateGameHomepageLayout] received request: id=%d", in.GetId())

	if l.svcCtx == nil || l.svcCtx.DAOManager == nil {
		l.Errorf("[RPC UpdateGameHomepageLayout] DAO Manager not available")
		return &platform_game.UpdateGameHomepageLayoutResp{
			Code:    constant.CodeInternalError,
			Message: "DAO Manager not available",
		}, nil
	}

	// 查询当前数据
	layout, err := l.svcCtx.DAOManager.GameHomepageLayout.GetGameHomepageLayoutByID(l.ctx, in.GetId())
	if err != nil {
		l.Errorf("[RPC UpdateGameHomepageLayout] failed to get layout: %v", err)
		return &platform_game.UpdateGameHomepageLayoutResp{
			Code:    constant.CodeInternalError,
			Message: err.Error(),
		}, nil
	}

	// 创建 snapshot，使用 Code 作为 TargetID
	snapshot = &logic.GameOperationSnapshot{TargetID: layout.Code}
	// 记录原始数据（只记录被修改的字段，且值应有变化）
	snapshot.Before = map[string]any{}
	if in.GetStatus() > 0 && in.GetStatus() != int32(layout.Status) {
		snapshot.Before["status"] = layout.Status
	}
	if in.GetSections() != nil && !utils.EqualJSON(in.GetSections(), layout.Sections) {
		snapshot.Before["sections"] = layout.Sections
	}

	layout, err = l.svcCtx.DAOManager.GameHomepageLayout.UpdateGameHomepageLayout(
		l.ctx,
		in.GetId(),
		in.GetSections(),
		int64(in.GetStatus()),
	)
	if err != nil {
		l.Errorf("[RPC UpdateGameHomepageLayout] update failed: %v", err)
		return &platform_game.UpdateGameHomepageLayoutResp{
			Code:    constant.CodeInternalError,
			Message: fmt.Sprintf("update failed: %v", err),
		}, nil
	}

	// 记录修改后的数据，字段要与Before一致
	snapshot.After = map[string]any{}
	if in.GetStatus() > 0 && in.GetStatus() != int32(layout.Status) {
		snapshot.After["status"] = in.GetStatus()
	}
	if in.GetSections() != nil && !utils.EqualJSON(in.GetSections(), layout.Sections) {
		snapshot.After["sections"] = in.GetSections()
	}

	l.Infof("[RPC UpdateGameHomepageLayout] success: id=%d", layout.ID)
	return &platform_game.UpdateGameHomepageLayoutResp{
		Code:    constant.CodeSuccess,
		Message: "ok",
		Data:    logic.GameHomepageLayoutModelToProto(layout),
	}, nil
}
