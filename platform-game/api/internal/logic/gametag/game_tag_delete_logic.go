// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package gametag

import (
	"context"
	"fmt"

	"github.com/zeromicro/go-zero/core/logx"
	"oa.98ent.com/p9/platform-game/api/internal/constant"
	"oa.98ent.com/p9/platform-game/api/internal/svc"
	"oa.98ent.com/p9/platform-game/api/internal/types"
	"oa.98ent.com/p9/platform-game/rpc/pb/platform_game"
)

type GameTagDeleteLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewGameTagDeleteLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GameTagDeleteLogic {
	return &GameTagDeleteLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *GameTagDeleteLogic) GameTagDelete(req *types.GameTagDeleteReq) (resp *types.GameTagDeleteResp, err error) {
	l.Infof("[API GameTagDelete] received req: id=%d", req.Id)

	if l.svcCtx == nil || l.svcCtx.GameGrpcClient == nil {
		l.Error("[API GameTagDelete] gRPC client not available")
		return nil, fmt.Errorf("gRPC client not available")
	}

	grpcReq := &platform_game.DeleteGameTagRequest{
		Id: req.Id,
	}

	client := l.svcCtx.GameGrpcClient.GetGameTagServiceClient()
	grpcResp, err := client.DeleteGameTag(l.ctx, grpcReq)
	if err != nil {
		l.Errorf("[API GameTagDelete] gRPC call failed: %v", err)
		return nil, err
	}

	if grpcResp == nil {
		l.Error("[API GameTagDelete] gRPC response is nil")
		return nil, fmt.Errorf("gRPC response is nil")
	}

	if grpcResp.Code != constant.CodeSuccess {
		l.Errorf("[API GameTagDelete] gRPC error: Code=%d, Message=%s", grpcResp.Code, grpcResp.Message)
		return nil, fmt.Errorf("gRPC error: %s", grpcResp.Message)
	}

	resp = &types.GameTagDeleteResp{
		Code:    grpcResp.Code,
		Message: grpcResp.Message,
	}

	l.Infof("[API GameTagDelete] success: id=%d", req.Id)
	return resp, nil
}
