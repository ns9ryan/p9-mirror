package gametagservicelogic

import (
	"context"

	"oa.98ent.com/p9/common/audit"
	"oa.98ent.com/p9/platform-game/rpc/internal/logic"
	"oa.98ent.com/p9/platform-game/rpc/internal/svc"
	"oa.98ent.com/p9/platform-game/rpc/pb/platform_game"

	"github.com/zeromicro/go-zero/core/logx"
)

type DeleteGameTagLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewDeleteGameTagLogic(ctx context.Context, svcCtx *svc.ServiceContext) *DeleteGameTagLogic {
	return &DeleteGameTagLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// 软删除游戏标签
func (l *DeleteGameTagLogic) DeleteGameTag(in *platform_game.DeleteGameTagRequest) (_ *platform_game.DeleteGameTagResp, err error) {
	if l.svcCtx == nil || l.svcCtx.DAOManager == nil {
		return &platform_game.DeleteGameTagResp{
			Code:    500,
			Message: "DAO Manager not available",
		}, nil
	}

	// 验证标签是否存在
	existingTag, err := l.svcCtx.DAOManager.GameTag.GetGameTagByIDNotDeleted(l.ctx, in.GetId())
	if err != nil || existingTag == nil {
		return &platform_game.DeleteGameTagResp{
			Code:    404,
			Message: "tag not found",
		}, nil
	}

	// 创建 snapshot，使用标签名称作为 TargetID
	snapshot := &logic.GameOperationSnapshot{TargetID: existingTag.Name}
	defer audit.Change(l.ctx, l.svcCtx.LogCenterRpc, "game.tag.delete", &err, func(error) audit.Operation {
		return snapshot.Operation("game-tag", err)
	})()

	snapshot.Before = map[string]any{
		"name":          existingTag.Name,
		"nameI18N":      existingTag.NameI18n,
		"matchKeywords": existingTag.MatchKeywords,
		"sortNo":        existingTag.SortNo,
		"status":        existingTag.Status,
	}

	// 软删除游戏标签
	_, err = l.svcCtx.DAOManager.GameTag.SoftDeleteGameTag(l.ctx, in.GetId())
	if err != nil {
		l.Errorf("[DeleteGameTag] delete failed: %v", err)
		return &platform_game.DeleteGameTagResp{
			Code:    500,
			Message: "delete failed",
		}, nil
	}

	snapshot.After = map[string]any{
		"name":          existingTag.Name,
		"nameI18N":      existingTag.NameI18n,
		"matchKeywords": existingTag.MatchKeywords,
		"sortNo":        existingTag.SortNo,
		"status":        existingTag.Status,
		"deleted":       true,
	}

	return &platform_game.DeleteGameTagResp{
		Code:    0,
		Message: "success",
	}, nil
}
