package gameservicelogic

import (
	"context"
	"fmt"

	"oa.98ent.com/p9/platform-game/rpc/ent"
	"oa.98ent.com/p9/platform-game/rpc/internal/constant"
	"oa.98ent.com/p9/platform-game/rpc/internal/logic"
	"oa.98ent.com/p9/platform-game/rpc/internal/svc"
	platformgame "oa.98ent.com/p9/platform-game/rpc/pb/platform_game"

	"github.com/zeromicro/go-zero/core/logx"
)

type GetGameLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewGetGameLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetGameLogic {
	return &GetGameLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// 获取单个游戏详情
func (l *GetGameLogic) GetGame(in *platformgame.GetGameRequest) (*platformgame.GetGameResp, error) {
	l.Infof("[RPC GetGame] received request: id=%d", in.GetId())

	if l.svcCtx == nil || l.svcCtx.DAOManager == nil {
		l.Errorf("[RPC GetGame] DAO Manager not available")
		return &platformgame.GetGameResp{
			Code:    constant.CodeInternalError,
			Message: "DAO Manager not available",
		}, nil
	}

	gameRecord, err := l.svcCtx.DAOManager.Game.GetGameByID(l.ctx, in.GetId())
	if err != nil {
		l.Errorf("[RPC GetGame] query failed: %v", err)
		return &platformgame.GetGameResp{
			Code:    constant.CodeInternalError,
			Message: "failed to get game: " + err.Error(),
		}, nil
	}

	// 查询关联的分类、供应商和渠道信息
	ext, err := GetGameExtInfo(l.ctx, l.svcCtx, gameRecord)
	if err != nil {
		l.Errorf("[RPC GetGame] query extended game info failed: %v", err)
		return &platformgame.GetGameResp{
			Code:    constant.CodeInternalError,
			Message: "failed to get extended game info: " + err.Error(),
		}, nil
	}
	return &platformgame.GetGameResp{
		Code:    constant.CodeSuccess,
		Message: "ok",
		Data:    logic.GameModelToProto(gameRecord, ext),
	}, nil
}

func GetGameExtInfo(ctx context.Context, svcCtx *svc.ServiceContext, gameRecord *ent.Game) (*logic.GameInfoExt, error) {
	ext := &logic.GameInfoExt{}

	if svcCtx == nil || svcCtx.DAOManager == nil {
		return nil, fmt.Errorf("DAO Manager not available")
	}

	// 获取游戏分类信息
	categoryCodeInfo := svcCtx.DAOManager.GameCategory.GetCategoryCodeInfo(ctx, gameRecord.CategoryCode)
	ext.CategoryCodeInfo = categoryCodeInfo

	// 获取游戏供应商信息
	provider, _ := svcCtx.DAOManager.GameProvider.GetGameProviderByCode(ctx, gameRecord.ProviderCode)
	providerName := ""
	if provider != nil {
		providerName = provider.Name
	}
	ext.ProviderName = providerName

	// 获取游戏渠道信息
	channel, _ := svcCtx.DAOManager.GameChannel.GetGameChannelByCode(ctx, gameRecord.ChannelCode)
	channelName := ""
	if channel != nil {
		channelName = channel.Name
	}
	ext.ChannelName = channelName

	// 获取游戏标签
	tagList, err := svcCtx.DAOManager.GameTag.GetTagNamesByGameCode(ctx, gameRecord.GameCode)
	if err != nil {
		// 记录错误但继续，不影响游戏信息的返回
		logx.Errorf("[GetGameExtInfo] get tag names failed: %v", err)
		tagList = []*platformgame.GameTag{}
	}
	ext.TagList = tagList

	return ext, nil
}
