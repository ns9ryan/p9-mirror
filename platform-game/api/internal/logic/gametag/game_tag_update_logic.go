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

type GameTagUpdateLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewGameTagUpdateLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GameTagUpdateLogic {
	return &GameTagUpdateLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *GameTagUpdateLogic) GameTagUpdate(req *types.GameTagUpdateReq) (resp *types.GameTagUpdateResp, err error) {
	l.Infof("[API GameTagUpdate] received req: id=%d", req.Id)

	if l.svcCtx == nil || l.svcCtx.GameGrpcClient == nil {
		l.Error("[API GameTagUpdate] gRPC client not available")
		return nil, fmt.Errorf("gRPC client not available")
	}

	grpcReq := &platform_game.UpdateGameTagRequest{
		Id:            req.Id,
		Name:          req.Name,
		NameI18N:      req.NameI18n,
		MatchKeywords: req.MatchKeywords,
		SortNo:        int64(req.SortNo),
		Status:        int64(req.Status),
		GameCheckList: convertToGameCheckItems(req.GameCheckList),
	}

	client := l.svcCtx.GameGrpcClient.GetGameTagServiceClient()
	grpcResp, err := client.UpdateGameTag(l.ctx, grpcReq)
	if err != nil {
		l.Errorf("[API GameTagUpdate] gRPC call failed: %v", err)
		return nil, err
	}

	if grpcResp == nil {
		l.Error("[API GameTagUpdate] gRPC response is nil")
		return nil, fmt.Errorf("gRPC response is nil")
	}

	if grpcResp.Code != constant.CodeSuccess {
		l.Errorf("[API GameTagUpdate] gRPC error: Code=%d, Message=%s", grpcResp.Code, grpcResp.Message)
		return nil, fmt.Errorf("gRPC error: %s", grpcResp.Message)
	}

	var data *types.GameTagInfo
	if grpcResp.Data != nil {
		data = logic.GameTagProtoToInfo(l.ctx, grpcResp.Data)
	}

	resp = &types.GameTagUpdateResp{
		Code:    grpcResp.Code,
		Message: grpcResp.Message,
		Data:    *data,
	}

	if data != nil {
		l.Infof("[API GameTagUpdate] success: id=%d", data.Id)
	} else {
		l.Error("[API GameTagUpdate] data is nil")
	}
	return resp, nil
}
