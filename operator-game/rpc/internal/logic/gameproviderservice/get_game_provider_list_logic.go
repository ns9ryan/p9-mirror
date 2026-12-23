package gameproviderservicelogic

import (
	"context"

	"oa.98ent.com/p9/operator-game/rpc/internal/svc"
	"oa.98ent.com/p9/operator-game/rpc/pb/operator_game"

	"github.com/zeromicro/go-zero/core/logx"
)

type GetGameProviderListLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewGetGameProviderListLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetGameProviderListLogic {
	return &GetGameProviderListLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// 获取游戏供应商列表
func (l *GetGameProviderListLogic) GetGameProviderList(in *operator_game.GetGameProviderListRequest) (*operator_game.GetGameProviderListResp, error) {
	if l.svcCtx == nil || l.svcCtx.DAOManager == nil {
		l.Errorf("[RPC GetGameProviderList] DAO Manager not available")
		return &operator_game.GetGameProviderListResp{
			Code:    500,
			Message: "DAO Manager not available",
		}, nil
	}

	gps, total, err := l.svcCtx.DAOManager.GameProvider.GetGameProviderList(l.ctx, in)
	if err != nil {
		l.Errorf("[RPC GetGameProviderList] query failed: %v", err)
		return &operator_game.GetGameProviderListResp{
			Code:    500,
			Message: "failed to get game provider list: " + err.Error(),
		}, nil
	}

	var items []*operator_game.ProviderInfo
	for _, gp := range gps {
		// 转换 Settings
		var settings *operator_game.GameProviderSettings
		if gp.Settings != nil {
			settings = &operator_game.GameProviderSettings{
				AllowedCountries: gp.Settings.AllowedCountries,
				BlockedCountries: gp.Settings.BlockedCountries,
			}
		}
		channel, _ := l.svcCtx.DAOManager.GameChannel.GetGameChannelByCode(l.ctx, gp.ChannelCode)
		channelName := ""
		if channel != nil {
			channelName = channel.Name
		}
		items = append(items, &operator_game.ProviderInfo{
			Id:           gp.ID,
			ProviderCode: gp.ProviderCode,
			ChannelCode:  gp.ChannelCode,
			ProviderName: gp.Name,
			ChannelName:  channelName,
			Abbreviation: gp.Abbreviation,
			LogoUrl:      gp.LogoURL,
			SortNo:       int32(gp.SortNo),
			Status:       int32(gp.Status),
			CreatedAt:    gp.CreatedAt.UnixMilli(),
			UpdatedAt:    gp.UpdatedAt.UnixMilli(),
			Settings:     settings,
			UserCode:     gp.UserCode,
			UserName:     gp.UserName,
		})
	}

	return &operator_game.GetGameProviderListResp{
		Code:     0,
		Message:  "ok",
		Items:    items,
		Total:    int64(total),
		Page:     in.Page,
		PageSize: in.PageSize,
	}, nil
}
