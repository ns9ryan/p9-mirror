// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package gametag

import (
	"context"
	"fmt"

	"github.com/zeromicro/go-zero/core/logx"
	"oa.98ent.com/p9/platform-game/api/internal/logic"
	"oa.98ent.com/p9/platform-game/api/internal/svc"
	"oa.98ent.com/p9/platform-game/api/internal/types"
	"oa.98ent.com/p9/platform-game/rpc/pb/platform_game"
)

type GameTagGetLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewGameTagGetLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GameTagGetLogic {
	return &GameTagGetLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *GameTagGetLogic) GameTagGet(req *types.GameTagGetReq) (resp *types.GameTagResp, err error) {
	l.Infof("[API GameTagGet] received req: tag_id=%d", req.TagId)

	if l.svcCtx == nil || l.svcCtx.GameGrpcClient == nil {
		l.Error("[API GameTagGet] gRPC client not available")
		return nil, fmt.Errorf("gRPC client not available")
	}

	gameCheckPage := req.GameCheckPage
	if gameCheckPage < 1 {
		gameCheckPage = 1
	}
	gameCheckPageSize := req.GameCheckPageSize
	if gameCheckPageSize < 1 {
		gameCheckPageSize = 10
	}
	if gameCheckPageSize > 1000 {
		gameCheckPageSize = 1000
	}

	grpcReq := &platform_game.GetGameTagRequest{
		TagId:                 int32(req.TagId),
		GameCheckPage:         int32(gameCheckPage),
		GameCheckPageSize:     int32(gameCheckPageSize),
		GameCheckStatus:       int32(req.GameCheckStatus),
		GameCheckCategoryCode: req.GameCheckCategoryCode,
		GameCheckProviderCode: req.GameCheckProviderCode,
	}

	client := l.svcCtx.GameGrpcClient.GetGameTagServiceClient()
	l.Infof("[API GameTagGet] calling gRPC service: GetGameTag with tag_id=%d", grpcReq.TagId)

	grpcResp, err := client.GetGameTag(l.ctx, grpcReq)
	if err != nil {
		l.Errorf("[API GameTagGet] gRPC call failed: %v", err)
		return nil, err
	}
	if grpcResp == nil {
		l.Error("[API GameTagGet] gRPC response is nil")
		return nil, fmt.Errorf("gRPC response is nil")
	}

	// 转换 proto 层的 GameTagInfo 到 API 层的 GameTagInfo
	var gameTagInfo *types.GameTagInfo
	if grpcResp.Item != nil {
		gameTagInfo = logic.GameTagProtoToInfo(l.ctx, grpcResp.Item)
	}

	// 转换游戏勾选列表
	gameCheckList := make([]types.TagGameCheckItemWithName, 0, len(grpcResp.GameCheckList))
	for _, item := range grpcResp.GameCheckList {
		gameCheckList = append(gameCheckList, types.TagGameCheckItemWithName{
			Code:        item.Code,
			Name:        item.Name,
			CheckStatus: int32(item.CheckStatus),
		})
	}

	resp = &types.GameTagResp{
		Item:              *gameTagInfo,
		GameCheckList:     gameCheckList,
		GameCheckTotal:    grpcResp.GameCheckTotal,
		GameCheckPage:     int32(gameCheckPage),
		GameCheckPageSize: int32(gameCheckPageSize),
	}

	if gameTagInfo != nil {
		l.Infof("[API GameTagGet] success: id=%d", gameTagInfo.Id)
	} else {
		l.Error("[API GameTagGet] gameTagInfo is nil")
	}
	return resp, nil
}
