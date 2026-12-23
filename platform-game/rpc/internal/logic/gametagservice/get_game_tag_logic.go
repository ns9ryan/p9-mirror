package gametagservicelogic

import (
	"context"
	"fmt"

	"oa.98ent.com/p9/platform-game/rpc/ent"
	"oa.98ent.com/p9/platform-game/rpc/internal/logic"
	"oa.98ent.com/p9/platform-game/rpc/internal/svc"
	"oa.98ent.com/p9/platform-game/rpc/internal/utils"
	"oa.98ent.com/p9/platform-game/rpc/pb/platform_game"

	"github.com/zeromicro/go-zero/core/logx"
)

type GetGameTagLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewGetGameTagLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetGameTagLogic {
	return &GetGameTagLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// 获取游戏标签
func (l *GetGameTagLogic) GetGameTag(in *platform_game.GetGameTagRequest) (*platform_game.GetGameTagResp, error) {
	// 参数校验
	if in.TagId <= 0 {
		return nil, fmt.Errorf("invalid tag ID")
	}
	page, pageSize := utils.HandlePage(int64(in.GameCheckPage), int64(in.GameCheckPageSize))
	// 计算分页参数
	offset := (page - 1) * pageSize
	limit := pageSize
	tagInfo, err := l.svcCtx.DAOManager.GameTag.GetGameTagByID(
		l.ctx,
		int64(in.TagId),
	)
	if err != nil {
		if ent.IsNotFound(err) {
			l.Infof("游戏标签未找到，标签ID: %d", in.TagId)
			return nil, fmt.Errorf("tag not found")
		} else {
			l.Errorf("获取游戏标签失败，标签ID: %d, 错误: %v", in.TagId, err)
			return nil, err
		}
	}
	// 获取游戏勾选列表
	gameCheckList, total, err := l.svcCtx.DAOManager.GameTag.GetGameCheckList(
		l.ctx,
		int64(in.TagId),
		in.GameCheckStatus,
		in.GameCheckCategoryCode,
		in.GameCheckProviderCode,
		offset,
		limit,
	)
	if err != nil {
		l.Errorf("获取游戏勾选列表失败，标签ID: %d, 错误: %v", in.TagId, err)
		return nil, err
	}

	return &platform_game.GetGameTagResp{
		Item: &platform_game.GameTagInfo{
			Id:            tagInfo.ID,
			Name:          tagInfo.Name,
			MatchKeywords: tagInfo.MatchKeywords,
			SortNo:        tagInfo.SortNo,
			Status:        tagInfo.Status,
			Source:        utils.JSON(tagInfo.Source),
			DeletedAt:     logic.IsDel(tagInfo.DeletedAt),
			UserCode:      tagInfo.UserCode,
			UserName:      tagInfo.UserName,
			CreatedAt:     int64(tagInfo.CreatedAt.Unix()),
			UpdatedAt:     int64(tagInfo.UpdatedAt.Unix()),
		},
		GameCheckList:     gameCheckList,
		GameCheckTotal:    total,
		GameCheckPage:     in.GameCheckPage,
		GameCheckPageSize: in.GameCheckPageSize,
	}, nil
}
