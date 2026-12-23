package gameservicelogic

import (
	"context"

	"oa.98ent.com/p9/operator-game/rpc/internal/svc"
	"oa.98ent.com/p9/operator-game/rpc/pb/operator_game"

	"github.com/zeromicro/go-zero/core/logx"
)

type GetGameListLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewGetGameListLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetGameListLogic {
	return &GetGameListLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// 获取游戏列表
func (l *GetGameListLogic) GetGameList(in *operator_game.GetGameListRequest) (*operator_game.GetGameListResp, error) {
	if l.svcCtx == nil || l.svcCtx.DAOManager == nil {
		l.Errorf("[RPC GetGameList] DAO Manager not available")
		return &operator_game.GetGameListResp{
			Code:    500,
			Message: "DAO Manager not available",
		}, nil
	}

	games, err := l.svcCtx.DAOManager.Game.GetGameList(l.ctx, in)
	if err != nil {
		l.Errorf("[RPC GetGameList] query failed: %v", err)
		return &operator_game.GetGameListResp{
			Code:    500,
			Message: "failed to get game list: " + err.Error(),
		}, nil
	}

	total, err := l.svcCtx.DAOManager.Game.CountGameList(l.ctx, in)
	if err != nil {
		l.Errorf("[RPC GetGameList] count failed: %v", err)
		return &operator_game.GetGameListResp{
			Code:    500,
			Message: "failed to count game list: " + err.Error(),
		}, nil
	}

	categoryInfoCache := make(map[string]*operator_game.GameCategoryCodeInfo)
	providerNameCache := make(map[string]string)
	channelNameCache := make(map[string]string)

	var items []*operator_game.GameInfo
	for _, g := range games {
		categoryCodeInfo, categoryCached := categoryInfoCache[g.CategoryCode]
		if !categoryCached {
			categoryCodeInfo = l.svcCtx.DAOManager.GameCategory.GetCategoryCodeInfo(l.ctx, g.CategoryCode)
			categoryInfoCache[g.CategoryCode] = categoryCodeInfo
		}

		providerName, providerCached := providerNameCache[g.ProviderCode]
		if !providerCached {
			provider, _ := l.svcCtx.DAOManager.GameProvider.GetGameProviderByCode(l.ctx, g.ProviderCode)
			if provider != nil {
				providerName = provider.Name
			}
			providerNameCache[g.ProviderCode] = providerName
		}

		channelName, channelCached := channelNameCache[g.ChannelCode]
		if !channelCached {
			channel, _ := l.svcCtx.DAOManager.GameChannel.GetGameChannelByCode(l.ctx, g.ChannelCode)
			if channel != nil {
				channelName = channel.Name
			}
			channelNameCache[g.ChannelCode] = channelName
		}

		items = append(items, &operator_game.GameInfo{
			Id:               g.ID,
			GameCode:         g.GameCode,
			Name:             g.Name,
			Status:           int32(g.Status),
			CategoryCode:     g.CategoryCode,
			ProviderCode:     g.ProviderCode,
			ChannelCode:      g.ChannelCode,
			CategoryCodeInfo: categoryCodeInfo,
			ProviderName:     providerName,
			ChannelName:      channelName,
			CurrencyCodeList: g.CurrencyList,
			TagList:          g.TagList,
			ProviderKey:      g.ProviderKey,
			ImageUrl:         g.ImageURL,
			SortNo:           g.SortNo,
			SupportsEmbed:    g.SupportsEmbed,
			SupportsRedirect: g.SupportsRedirect,
			CreatedAt:        g.CreatedAt.UnixMilli(),
			UpdatedAt:        g.UpdatedAt.UnixMilli(),
			UserCode:         g.UserCode,
			UserName:         g.UserName,
		})
	}

	return &operator_game.GetGameListResp{
		Code:     0,
		Message:  "ok",
		Items:    items,
		Total:    int64(total),
		Page:     int32(in.Page),
		PageSize: int32(in.PageSize),
	}, nil
}
