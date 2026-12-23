// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package homepage_layout

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/zeromicro/go-zero/core/logx"
	"oa.98ent.com/p9/platform-game/api/internal/constant"
	"oa.98ent.com/p9/platform-game/api/internal/svc"
	"oa.98ent.com/p9/platform-game/api/internal/types"
	"oa.98ent.com/p9/platform-game/rpc/pb/platform_game"
)

type GameHomepageLayoutUpdateLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewGameHomepageLayoutUpdateLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GameHomepageLayoutUpdateLogic {
	return &GameHomepageLayoutUpdateLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *GameHomepageLayoutUpdateLogic) GameHomepageLayoutUpdate(req *types.GameHomepageLayoutUpdateReq) (resp *types.GameHomepageLayoutUpdateResp, err error) {
	// API calls gRPC service to perform database operations
	if l.svcCtx == nil || l.svcCtx.GameGrpcClient == nil {
		l.Error("[API GameHomepageLayoutUpdate] gRPC client not available")
		return nil, fmt.Errorf("gRPC client not available")
	}

	sections := []*platform_game.Section{}
	err = json.Unmarshal([]byte(req.Sections), &sections)
	if err != nil {
		l.Errorf("[API GameHomepageLayoutUpdate] Failed to unmarshal sections: %v", err)
		return nil, fmt.Errorf("Failed to unmarshal sections: %v", err)
	}

	// Build gRPC request
	grpcReq := &platform_game.UpdateGameHomepageLayoutRequest{
		Id:       req.ID,
		Sections: sections,
		Status:   req.Status,
	}

	// Call RPC service
	grpcResp, err := l.svcCtx.GameGrpcClient.GetGameHomepageLayoutServiceClient().UpdateGameHomepageLayout(l.ctx, grpcReq)
	if err != nil {
		l.Errorf("[API GameHomepageLayoutUpdate] gRPC call failed: %v", err)
		return nil, fmt.Errorf("gRPC call failed: %s", err.Error())
	}

	if grpcResp == nil {
		l.Error("[API GameHomepageLayoutUpdate] gRPC response is nil")
		return nil, fmt.Errorf("gRPC response is nil")
	}

	// Check return code
	if grpcResp.Code != constant.CodeSuccess {
		l.Errorf("[API GameHomepageLayoutUpdate] gRPC error: Code=%d, Message=%s", grpcResp.Code, grpcResp.Message)
		return nil, fmt.Errorf("gRPC error: %s", grpcResp.Message)
	}

	l.Infof("[API GameHomepageLayoutUpdate] success: id=%d", req.ID)
	return &types.GameHomepageLayoutUpdateResp{}, nil
}
