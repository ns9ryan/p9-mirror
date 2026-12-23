package gameservicelogic

import (
	"context"
	"fmt"

	"github.com/zeromicro/go-zero/core/logx"
	"oa.98ent.com/p9/platform-game/rpc/internal/constant"
	"oa.98ent.com/p9/platform-game/rpc/internal/svc"
	"oa.98ent.com/p9/platform-game/rpc/pb/platform_game"
)

type GetPublishedGameListLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewGetPublishedGameListLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetPublishedGameListLogic {
	return &GetPublishedGameListLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// 获取已发布的游戏列表（供分站同步）
func (l *GetPublishedGameListLogic) GetPublishedGameList(in *platform_game.GetPublishedGameListRequest) (*platform_game.GetPublishedGameListResp, error) {
	// 验证请求参数
	if in.OperatorCode == "" {
		return nil, fmt.Errorf("operator_code is required")
	}

	if in.Page <= 0 {
		in.Page = 1
	}
	if in.PageSize <= 0 {
		in.PageSize = 10
	}

	offset := (in.Page - 1) * in.PageSize
	limit := in.PageSize

	// 获取分站对应的所有游戏代码
	gameCodes, err := l.svcCtx.DAOManager.OperatorGameAllocation.FindCodesByOperatorCodeAndType(l.ctx, in.OperatorCode, constant.ResourceTypeGame)
	if err != nil {
		l.Errorf("FindCodesByOperatorCodeAndType failed: %v", err)
		return nil, err
	}

	// 获取游戏信息
	games, total, err := l.svcCtx.DAOManager.Game.GetPublishedGameList(l.ctx, gameCodes, int64(offset), int64(limit))
	if err != nil {
		l.Errorf("GetPublishedGameList failed: %v", err)
		return nil, err
	}

	// 转换为proto消息
	items := make([]*platform_game.PublishedGameInfo, 0, len(games))
	for _, game := range games {
		tagList, err := l.svcCtx.DAOManager.GameTag.GetTagNamesByGameCode(l.ctx, game.GameCode)
		if err != nil {
			// 记录错误但继续，不影响游戏信息的返回
			logx.Errorf("[GetPublishedGameList] get tag names failed: %v", err)
			tagList = []*platform_game.GameTag{}
		}
		items = append(items, &platform_game.PublishedGameInfo{
			Id:               game.ID,
			GameCode:         game.GameCode,
			CategoryCode:     game.CategoryCode,
			ProviderCode:     game.ProviderCode,
			ChannelCode:      game.ChannelCode,
			CurrencyCodeList: game.CurrencyList,
			TagList:          tagList,
			Name:             game.Name,
			ProviderKey:      game.ProviderKey,
			ImageUrl:         game.ImageURL,
			SortNo:           game.SortNo,
			SupportsEmbed:    game.SupportsEmbed,
			SupportsRedirect: game.SupportsRedirect,
			Status:           int32(game.Status),
			CreatedAt:        game.CreatedAt.Unix() * 1000, // 转换为毫秒时间戳
			UpdatedAt:        game.UpdatedAt.Unix() * 1000,
		})
	}

	return &platform_game.GetPublishedGameListResp{
		GameItems: items,
		Total:     int64(total),
		Page:      in.Page,
		PageSize:  in.PageSize,
	}, nil
}
