package gamehomepagelayoutservicelogic

import (
	"context"
	"encoding/json"

	"oa.98ent.com/p9/platform-game/rpc/internal/svc"
	"oa.98ent.com/p9/platform-game/rpc/pb/platform_game"

	"github.com/zeromicro/go-zero/core/logx"
)

type GetPublishedGameHomepageLayoutListLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewGetPublishedGameHomepageLayoutListLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetPublishedGameHomepageLayoutListLogic {
	return &GetPublishedGameHomepageLayoutListLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// 获取已发布的游戏首页版面列表（供分站同步）
func (l *GetPublishedGameHomepageLayoutListLogic) GetPublishedGameHomepageLayoutList(in *platform_game.GetPublishedGameHomepageLayoutListRequest) (*platform_game.GetPublishedGameHomepageLayoutListResp, error) {
	// 获取首页版面信息
	layouts, err := l.svcCtx.DAOManager.GameHomepageLayout.GetAllGameHomepageLayouts(l.ctx)
	if err != nil {
		l.Errorf("GetPublishedGameHomepageLayoutList failed: %v", err)
		return nil, err
	}

	// 转换为proto消息
	items := make([]*platform_game.PublishedGameHomepageLayoutInfo, 0, len(layouts))
	for _, layout := range layouts {
		// 将 sections JSON 转换为 JSON 字符串
		sectionsBytes, err := json.Marshal(layout.Sections)
		if err != nil {
			l.Errorf("Marshal sections failed: %v", err)
			sectionsBytes = []byte("[]")
		}

		items = append(items, &platform_game.PublishedGameHomepageLayoutInfo{
			Id:        layout.ID,
			Code:      layout.Code,
			Status:    int32(layout.Status),
			Sections:  string(sectionsBytes),
			CreatedAt: layout.CreatedAt.Unix() * 1000, // 转换为毫秒时间戳
			UpdatedAt: layout.UpdatedAt.Unix() * 1000,
		})
	}

	return &platform_game.GetPublishedGameHomepageLayoutListResp{
		Items: items,
	}, nil
}
