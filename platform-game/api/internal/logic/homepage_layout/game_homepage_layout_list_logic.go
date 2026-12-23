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

type GameHomepageLayoutListLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewGameHomepageLayoutListLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GameHomepageLayoutListLogic {
	return &GameHomepageLayoutListLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *GameHomepageLayoutListLogic) GameHomepageLayoutList(req *types.GameHomepageLayoutListReq) (resp *types.GameHomepageLayoutListResp, err error) {
	l.Infof("[API GameHomepageLayoutList] received req: page=%d, page_size=%d", req.Page, req.PageSize)

	if l.svcCtx == nil || l.svcCtx.GameGrpcClient == nil {
		l.Error("[API GameHomepageLayoutList] gRPC client not available")
		return nil, fmt.Errorf("gRPC client not available")
	}

	grpcReq := &platform_game.GetGameHomepageLayoutListRequest{
		Page:     int32(req.Page),
		PageSize: int32(req.PageSize),
		Code:     req.Code,
		Status:   req.Status,
	}

	client := l.svcCtx.GameGrpcClient.GetGameHomepageLayoutServiceClient()
	grpcResp, err := client.GetGameHomepageLayoutList(l.ctx, grpcReq)
	if err != nil {
		l.Errorf("[API GameHomepageLayoutList] gRPC call failed: %v", err)
		return nil, err
	}

	if grpcResp == nil {
		l.Error("[API GameHomepageLayoutList] gRPC response is nil")
		return nil, fmt.Errorf("gRPC response is nil")
	}

	if grpcResp.Code != constant.CodeSuccess {
		l.Errorf("[API GameHomepageLayoutList] gRPC error: Code=%d, Message=%s", grpcResp.Code, grpcResp.Message)
		return nil, fmt.Errorf("gRPC error: %s", grpcResp.Message)
	}

	items := make([]types.GameHomepageLayoutInfo, 0, len(grpcResp.Items))
	for _, item := range grpcResp.Items {
		items = append(items, *logic.GameHomepageLayoutProtoToResponse(l.ctx, item))
	}

	resp = &types.GameHomepageLayoutListResp{
		List:  items,
		Total: grpcResp.Total,
	}

	l.Infof("[API GameHomepageLayoutList] success: total=%d", grpcResp.Total)
	return resp, nil
}
