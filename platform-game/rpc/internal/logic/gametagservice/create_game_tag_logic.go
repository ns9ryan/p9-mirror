package gametagservicelogic

import (
	"context"

	"oa.98ent.com/p9/common/audit"
	"oa.98ent.com/p9/platform-game/rpc/ent"
	"oa.98ent.com/p9/platform-game/rpc/internal/logic"
	"oa.98ent.com/p9/platform-game/rpc/internal/svc"
	"oa.98ent.com/p9/platform-game/rpc/pb/platform_game"

	"github.com/zeromicro/go-zero/core/logx"
)

type CreateGameTagLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewCreateGameTagLogic(ctx context.Context, svcCtx *svc.ServiceContext) *CreateGameTagLogic {
	return &CreateGameTagLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// 新增游戏标签
func (l *CreateGameTagLogic) CreateGameTag(in *platform_game.CreateGameTagRequest) (_ *platform_game.CreateGameTagResp, err error) {
	snapshot := &logic.GameOperationSnapshot{TargetID: ""}
	defer audit.Change(l.ctx, l.svcCtx.LogCenterRpc, "game.tag.create", &err, func(error) audit.Operation {
		return snapshot.Operation("game-tag", err)
	})()

	if l.svcCtx == nil || l.svcCtx.DAOManager == nil {
		return &platform_game.CreateGameTagResp{
			Code:    500,
			Message: "DAO Manager not available",
		}, nil
	}

	if in.GetName() == "" {
		l.Errorf("[CreateGameTag] name is required")
		return &platform_game.CreateGameTagResp{
			Code:    400,
			Message: "name is required",
		}, nil
	}

	// 查询名称存不存在
	existingTag, err := l.svcCtx.DAOManager.GameTag.GetGameTagByName(l.ctx, in.GetName())
	if err != nil {
		l.Errorf("[CreateGameTag] check existing tag failed: %v", err)
		return &platform_game.CreateGameTagResp{
			Code:    500,
			Message: err.Error(),
		}, nil
	}
	if existingTag != nil {
		l.Errorf("[CreateGameTag] name already exists: %s", in.GetName())
		return &platform_game.CreateGameTagResp{
			Code:    400,
			Message: "name already exists",
		}, nil
	}

	// 创建游戏标签
	tag, err := l.svcCtx.DAOManager.GameTag.CreateGameTag(
		l.ctx,
		in.GetName(),
		in.GetNameI18N(),
		in.GetMatchKeywords(),
		int64(in.GetStatus()),
		in.GetGameCheckList(),
	)
	if err != nil {
		l.Errorf("[CreateGameTag] create failed: %v", err)
		return &platform_game.CreateGameTagResp{
			Code:    500,
			Message: err.Error(),
		}, nil
	}

	// 更新 snapshot TargetID 为标签名称
	snapshot.TargetID = tag.Name
	snapshot.After = map[string]any{
		"name":          tag.Name,
		"nameI18N":      tag.NameI18n,
		"matchKeywords": tag.MatchKeywords,
		"sortNo":        tag.SortNo,
		"status":        tag.Status,
	}
	dataList := logic.GameTagModelToProtoList(l.svcCtx, l.ctx, []*ent.GameTag{tag})

	if len(dataList) == 0 {
		return &platform_game.CreateGameTagResp{
			Code:    0,
			Message: "success",
			Data:    nil,
		}, nil
	}
	return &platform_game.CreateGameTagResp{
		Code:    0,
		Message: "success",
		Data:    dataList[0],
	}, nil
}
