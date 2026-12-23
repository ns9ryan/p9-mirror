// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package game

import (
	"context"
	"fmt"

	"oa.98ent.com/p9/platform-game/api/internal/constant"
	"oa.98ent.com/p9/platform-game/api/internal/logic"
	"oa.98ent.com/p9/platform-game/api/internal/svc"
	"oa.98ent.com/p9/platform-game/api/internal/types"
	"oa.98ent.com/p9/platform-game/rpc/pb/platform_game"

	"github.com/zeromicro/go-zero/core/logx"
)

type GameListLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewGameListLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GameListLogic {
	return &GameListLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *GameListLogic) GameList(req *types.GameListReq) (resp *types.GameListResp, err error) {
	l.Infof("[API GameList] received req: page=%d, page_size=%d, game_code=%s, name=%s, category_code=%s, provider_code=%s, channel_code=%s, tag_id_list=%v, status=%d, is_deleted=%d, sort_by='%s', sort_order='%s'",
		req.Page, req.PageSize, req.GameCode, req.Name, req.CategoryCode, req.ProviderCode, req.ChannelCode, req.TagIdList, req.Status, req.IsDeleted, req.SortBy, req.SortOrder)

	if l.svcCtx == nil || l.svcCtx.GameGrpcClient == nil {
		l.Errorf("[API GameList] gRPC client not available")
		return nil, fmt.Errorf("gRPC client not available")
	}

	grpcReq := &platform_game.GetGameListRequest{
		Page:         int32(req.Page),
		PageSize:     int32(req.PageSize),
		GameCode:     req.GameCode,
		Name:         req.Name,
		CategoryCode: req.CategoryCode,
		ProviderCode: req.ProviderCode,
		ChannelCode:  req.ChannelCode,
		TagIdList:    req.TagIdList,
		Status:       int32(req.Status),
		IsDeleted:    int32(req.IsDeleted),
	}

	grpcResp, err := l.svcCtx.GameGrpcClient.GetGameServiceClient().GetGameList(l.ctx, grpcReq)
	if err != nil {
		l.Errorf("[API GameList] gRPC call failed: %v", err)
		return nil, fmt.Errorf("gRPC call failed: %s", err.Error())
	}

	if grpcResp.Code != constant.CodeSuccess {
		l.Errorf("[API GameList] gRPC error: Code=%d, Message=%s", grpcResp.Code, grpcResp.Message)
		return nil, fmt.Errorf("gRPC error: %s", grpcResp.Message)
	}

	// 转换 proto 消息为 API 响应类型
	items := make([]types.GameResp, 0, len(grpcResp.Items))
	for _, data := range grpcResp.Items {
		items = append(items, *logic.GameProtoToResponse(l.ctx, data))
	}

	resp = &types.GameListResp{
		List:  items,
		Total: grpcResp.Total,
	}

	l.Infof("[API GameList] query success: total=%d, returned=%d", grpcResp.Total, len(items))
	return resp, nil
}
