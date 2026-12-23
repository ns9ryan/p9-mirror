// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package homepage_layout

import (
	"context"

	"oa.98ent.com/p9/operator-game/api/internal/logic"
	"oa.98ent.com/p9/operator-game/api/internal/svc"
	"oa.98ent.com/p9/operator-game/api/internal/types"
	pb "oa.98ent.com/p9/operator-game/rpc/pb/operator_game"

	"github.com/zeromicro/go-zero/core/logx"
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
	// 构建 RPC 请求
	pbReq := &pb.GetGameHomepageLayoutListRequest{
		Page:     int32(req.Page),
		PageSize: int32(req.PageSize),
		Code:     req.Code,
		Status:   int32(req.Status),
	}

	// 调用 RPC 服务
	pbResp, err := l.svcCtx.OperatorGameGrpcClient.GetGameHomepageLayoutServiceClient().GetGameHomepageLayoutList(l.ctx, pbReq)
	if err != nil {
		l.Errorf("GetGameHomepageLayoutList failed: %v", err)
		return nil, err
	}

	// 转换响应数据
	var respList []types.GameHomepageLayoutResp
	for _, item := range pbResp.Items {
		respList = append(respList, *logic.GameHomepageLayoutProtoToResponse(l.ctx, item))
	}

	return &types.GameHomepageLayoutListResp{
		List:     respList,
		Total:    pbResp.Total,
		Page:     pbResp.Page,
		PageSize: pbResp.PageSize,
	}, nil
}
