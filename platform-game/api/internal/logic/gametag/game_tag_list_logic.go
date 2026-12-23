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

type GameTagListLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewGameTagListLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GameTagListLogic {
	return &GameTagListLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *GameTagListLogic) GameTagList(req *types.GameTagListReq) (resp *types.GameTagListResp, err error) {
	l.Infof("[API GameTagList] received req: page=%d, page_size=%d, name=%s", req.Page, req.PageSize, req.Name)

	if l.svcCtx == nil || l.svcCtx.GameGrpcClient == nil {
		l.Error("[API GameTagList] gRPC client not available")
		return nil, fmt.Errorf("gRPC client not available")
	}

	page := req.Page
	if page < 1 {
		page = 1
	}
	pageSize := req.PageSize
	if pageSize < 1 {
		pageSize = 20
	}
	if pageSize > 1000 {
		pageSize = 1000
	}

	grpcReq := &platform_game.GetGameTagListRequest{
		Page:      int32(page),
		PageSize:  int32(pageSize),
		Name:      req.Name,
		Status:    int32(req.Status),
		IsDeleted: int32(req.IsDeleted),
	}

	client := l.svcCtx.GameGrpcClient.GetGameTagServiceClient()
	grpcResp, err := client.GetGameTagList(l.ctx, grpcReq)
	if err != nil {
		l.Errorf("[API GameTagList] gRPC call failed: %v", err)
		return nil, err
	}

	if grpcResp == nil {
		l.Error("[API GameTagList] gRPC response is nil")
		return nil, fmt.Errorf("gRPC response is nil")
	}

	if grpcResp.Code != constant.CodeSuccess {
		l.Errorf("[API GameTagList] gRPC error: Code=%d, Message=%s", grpcResp.Code, grpcResp.Message)
		return nil, fmt.Errorf("gRPC error: %s", grpcResp.Message)
	}

	items := make([]types.GameTagInfo, 0, len(grpcResp.Items))
	for _, item := range grpcResp.Items {
		items = append(items, *logic.GameTagProtoToInfo(l.ctx, item))
	}

	resp = &types.GameTagListResp{
		Items:    items,
		Total:    grpcResp.Total,
		Page:     int32(page),
		PageSize: int32(pageSize),
	}

	l.Infof("[API GameTagList] success: total=%d", grpcResp.Total)
	return resp, nil
}
