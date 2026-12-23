// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package gametag

import (
	"context"
	"fmt"

	"github.com/zeromicro/go-zero/core/logx"
	"oa.98ent.com/p9/platform-game/api/internal/constant"
	"oa.98ent.com/p9/platform-game/api/internal/logic"
	"oa.98ent.com/p9/platform-game/api/internal/svc"
	"oa.98ent.com/p9/platform-game/api/internal/types"
	"oa.98ent.com/p9/platform-game/rpc/pb/platform_game"
)

type GameTagCreateLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewGameTagCreateLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GameTagCreateLogic {
	return &GameTagCreateLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *GameTagCreateLogic) GameTagCreate(req *types.GameTagCreateReq) (resp *types.GameTagCreateResp, err error) {
	l.Infof("[API GameTagCreate] received req: name=%s", req.Name)

	if l.svcCtx == nil || l.svcCtx.GameGrpcClient == nil {
		l.Error("[API GameTagCreate] gRPC client not available")
		return nil, fmt.Errorf("gRPC client not available")
	}

	grpcReq := &platform_game.CreateGameTagRequest{
		Name:          req.Name,
		NameI18N:      req.NameI18n,
		MatchKeywords: req.MatchKeywords,
		Status:        int64(req.Status),
		GameCheckList: convertToGameCheckItems(req.GameCheckList),
	}

	client := l.svcCtx.GameGrpcClient.GetGameTagServiceClient()
	grpcResp, err := client.CreateGameTag(l.ctx, grpcReq)
	if err != nil {
		l.Errorf("[API GameTagCreate] gRPC call failed: %v", err)
		return nil, err
	}

	if grpcResp == nil {
		l.Error("[API GameTagCreate] gRPC response is nil")
		return nil, fmt.Errorf("gRPC response is nil")
	}

	if grpcResp.Code != constant.CodeSuccess {
		l.Errorf("[API GameTagCreate] gRPC error: Code=%d, Message=%s", grpcResp.Code, grpcResp.Message)
		return nil, fmt.Errorf("gRPC error: %s", grpcResp.Message)
	}

	var data *types.GameTagInfo
	if grpcResp.Data != nil {
		data = logic.GameTagProtoToInfo(l.ctx, grpcResp.Data)
	}

	resp = &types.GameTagCreateResp{
		Code:    grpcResp.Code,
		Message: grpcResp.Message,
		Data:    *data,
	}

	if data != nil {
		l.Infof("[API GameTagCreate] success: id=%d", data.Id)
	} else {
		l.Error("[API GameTagCreate] data is nil")
	}
	return resp, nil
}

// convertToGameCheckItems 将 API 层的 GameCheckItem 转换为 proto 层的 TagGameCheckItem
func convertToGameCheckItems(items []types.TagGameCheckItem) []*platform_game.TagGameCheckItem {
	if len(items) == 0 {
		return nil
	}

	result := make([]*platform_game.TagGameCheckItem, 0, len(items))
	for _, item := range items {
		if item.Code != "" {
			result = append(result, &platform_game.TagGameCheckItem{
				Code:         item.Code,
				CategoryCode: item.CategoryCode,
				ProviderCode: item.ProviderCode,
				CheckStatus:  int32(item.CheckStatus),
			})
		}
	}
	return result
}
