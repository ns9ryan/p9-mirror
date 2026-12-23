package gameproviderservicelogic

import (
	"context"
	"fmt"

	"oa.98ent.com/p9/platform-game/rpc/internal/constant"
	"oa.98ent.com/p9/platform-game/rpc/internal/logic"
	"oa.98ent.com/p9/platform-game/rpc/internal/svc"
	"oa.98ent.com/p9/platform-game/rpc/internal/utils"
	platformgame "oa.98ent.com/p9/platform-game/rpc/pb/platform_game"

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
func (l *GetGameProviderListLogic) GetGameProviderList(in *platformgame.GetGameProviderListRequest) (*platformgame.GetGameProviderListResp, error) {
	l.Infof("[RPC GetGameProviderList] received req: page=%d, page_size=%d, provider_code=%s, channel_code=%s, allowed_country_code=%s, blocked_country_code=%s, status=%d, is_deleted=%d",
		in.Page, in.PageSize, in.ProviderCode, in.ChannelCode, in.AllowedCountryCode, in.BlockedCountryCode, in.Status, in.IsDeleted)
	if l.svcCtx == nil || l.svcCtx.DAOManager == nil {
		l.Errorf("[RPC GetGameProviderList] DAO Manager not available")
		return &platformgame.GetGameProviderListResp{
			Code:    constant.CodeInternalError,
			Message: "DAO Manager not available",
		}, nil
	}

	page, pageSize := utils.HandlePage(int64(in.Page), int64(in.PageSize))
	offset := (page - 1) * pageSize

	providers, total, err := l.svcCtx.DAOManager.GameProvider.GetGameProviderList(
		l.ctx,
		in.GetIsDeleted(),
		in.GetStatus(),
		in.GetProviderCode(),
		in.GetChannelCode(),
		in.GetName(),
		in.GetAbbreviation(),
		in.GetAllowedCountryCode(),
		in.GetBlockedCountryCode(),
		offset,
		pageSize,
	)
	if err != nil {
		l.Errorf("[RPC GetGameProviderList] query failed: %v", err)
		return &platformgame.GetGameProviderListResp{
			Code:    constant.CodeInternalError,
			Message: fmt.Sprintf("query failed: %v", err),
		}, nil
	}
	providerList := make([]*platformgame.ProviderInfo, 0, len(providers))
	for _, provider := range providers {
		if provider == nil {
			continue
		}
		channelName := ""
		channel, err := l.svcCtx.DAOManager.GameChannel.GetGameChannelByCode(l.ctx, provider.ChannelCode)
		if err != nil {
			l.Errorf("[RPC GetGameProviderList] get channel by code failed: %v", err)
		}
		if err == nil && channel != nil {
			channelName = channel.Name
		}
		providerList = append(providerList, logic.ProviderModelToProto(provider, channelName))
	}

	l.Infof("[RPC GetGameProviderList] success: total=%d", total)
	return &platformgame.GetGameProviderListResp{
		Code:    constant.CodeSuccess,
		Message: "success",
		Items:   providerList,
		Total:   int64(total),
	}, nil
}
