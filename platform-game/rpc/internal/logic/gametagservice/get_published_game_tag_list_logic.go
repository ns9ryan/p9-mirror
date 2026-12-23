package gametagservicelogic

import (
	"context"

	"oa.98ent.com/p9/platform-game/rpc/internal/svc"
	"oa.98ent.com/p9/platform-game/rpc/pb/platform_game"

	"github.com/zeromicro/go-zero/core/logx"
)

type GetPublishedGameTagListLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewGetPublishedGameTagListLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetPublishedGameTagListLogic {
	return &GetPublishedGameTagListLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// 获取已发布的游戏标签列表（供分站同步）
func (l *GetPublishedGameTagListLogic) GetPublishedGameTagList(in *platform_game.GetPublishedGameTagListRequest) (*platform_game.GetPublishedGameTagListResp, error) {
	// 获取标签信息
	tags, err := l.svcCtx.DAOManager.GameTag.GetAllGameTagList(l.ctx)
	if err != nil {
		l.Errorf("GetAllGameTagList failed: %v", err)
		return nil, err
	}

	// 转换为proto消息
	items := make([]*platform_game.PublishedGameTagInfo, 0, len(tags))
	for _, tag := range tags {
		items = append(items, &platform_game.PublishedGameTagInfo{
			Id:            tag.ID,
			Name:          tag.Name,
			NameI18N:      tag.NameI18n,
			MatchKeywords: tag.MatchKeywords,
			Status:        int32(tag.Status),
			SortNo:        tag.SortNo,
			CreatedAt:     tag.CreatedAt.Unix() * 1000, // 转换为毫秒时间戳
			UpdatedAt:     tag.UpdatedAt.Unix() * 1000,
		})
	}

	return &platform_game.GetPublishedGameTagListResp{
		Items: items,
	}, nil
}
