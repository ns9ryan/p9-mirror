// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package provider

import (
	"context"

	"fmt"

	"oa.98ent.com/p9/platform-game/api/internal/constant"
	"oa.98ent.com/p9/platform-game/api/internal/svc"
	"oa.98ent.com/p9/platform-game/api/internal/types"
	"oa.98ent.com/p9/platform-game/rpc/pb/platform_game"

	"github.com/bytedance/gopkg/util/logger"
	"github.com/zeromicro/go-zero/core/logx"
)

type GameProviderUpdateLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewGameProviderUpdateLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GameProviderUpdateLogic {
	return &GameProviderUpdateLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *GameProviderUpdateLogic) GameProviderUpdate(req *types.GameProviderUpdateReq) (resp *types.GameProviderUpdateResp, err error) {
	if l.svcCtx == nil || l.svcCtx.GameGrpcClient == nil {
		logger.Error("[API GameProviderUpdate] gRPC client not available")
		return nil, fmt.Errorf("gRPC client not available")
	}
	allowedCountries := []string{}
	blockedCountries := []string{}
	for _, country := range req.Settings.AllowedCountries {
		allowedCountries = append(allowedCountries, country.Code)
	}
	for _, country := range req.Settings.BlockedCountries {
		blockedCountries = append(blockedCountries, country.Code)
	}
	settings := &platform_game.GameProviderSettings{
		AllowedCountries: allowedCountries,
		BlockedCountries: blockedCountries,
	}
	grpcReq := &platform_game.UpdateGameProviderRequest{
		Id:          req.ID,
		SortNo:      req.SortNo,
		Status:      int32(req.Status),
		LogoUrl:     req.LogoUrl,
		Settings:    settings,
		ForceLogout: req.ForceLogout,
	}

	grpcResp, err := l.svcCtx.GameGrpcClient.GetGameProviderServiceClient().UpdateGameProvider(l.ctx, grpcReq)
	if err != nil {
		logger.Errorf("[API GameProviderUpdate] gRPC call failed: %v", err)
		return nil, fmt.Errorf("gRPC call failed: %s", err.Error())
	}

	if grpcResp == nil {
		logger.Error("[API GameProviderUpdate] gRPC response is nil")
		return nil, fmt.Errorf("gRPC response is nil")
	}

	if grpcResp.Code != constant.CodeSuccess {
		logger.Errorf("[API GameProviderUpdate] gRPC error: Code=%d, Message=%s", grpcResp.Code, grpcResp.Message)
		return nil, fmt.Errorf("gRPC error: %s", grpcResp.Message)
	}

	logger.Infof("[API GameProviderUpdate] success: id=%d", req.ID)
	return &types.GameProviderUpdateResp{}, nil
}
