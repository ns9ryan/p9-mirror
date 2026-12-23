// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package homepage_layout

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

type GameHomepageLayoutGetLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewGameHomepageLayoutGetLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GameHomepageLayoutGetLogic {
	return &GameHomepageLayoutGetLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *GameHomepageLayoutGetLogic) GameHomepageLayoutGet(req *types.GameHomepageLayoutGetReq) (resp *types.GameHomepageLayoutInfo, err error) {
	l.Infof("[API GameHomepageLayoutGet] received req: id=%d", req.ID)

	if l.svcCtx == nil || l.svcCtx.GameGrpcClient == nil {
		l.Error("[API GameHomepageLayoutGet] gRPC client not available")
		return nil, fmt.Errorf("gRPC client not available")
	}

	grpcReq := &platform_game.GetGameHomepageLayoutRequest{
		Id: req.ID,
	}

	client := l.svcCtx.GameGrpcClient.GetGameHomepageLayoutServiceClient()
	l.Infof("[API GameHomepageLayoutGet] calling gRPC service: GetGameHomepageLayout with id=%d", grpcReq.Id)

	grpcResp, err := client.GetGameHomepageLayout(l.ctx, grpcReq)
	if err != nil {
		l.Errorf("[API GameHomepageLayoutGet] gRPC call failed: %v", err)
		return nil, err
	}

	l.Infof("[API GameHomepageLayoutGet] gRPC response received: grpcResp=%+v", grpcResp)

	if grpcResp == nil || grpcResp.Data == nil {
		l.Error("[API GameHomepageLayoutGet] gRPC response data is nil")
		return nil, fmt.Errorf("gRPC response data is nil")
	}

	if grpcResp.Code != constant.CodeSuccess {
		l.Errorf("[API GameHomepageLayoutGet] gRPC error: Code=%d, Message=%s", grpcResp.Code, grpcResp.Message)
		return nil, fmt.Errorf("gRPC error: %s", grpcResp.Message)
	}

	item := grpcResp.Data
	resp = logic.GameHomepageLayoutProtoToResponse(l.ctx, item)

	l.Infof("[API GameHomepageLayoutGet] success: id=%d", item.Id)
	return resp, nil
}
