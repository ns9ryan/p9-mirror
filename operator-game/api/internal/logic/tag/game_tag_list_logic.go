// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package tag

import (
	"context"

	"oa.98ent.com/p9/operator-game/api/internal/logic"
	"oa.98ent.com/p9/operator-game/api/internal/svc"
	"oa.98ent.com/p9/operator-game/api/internal/types"
	pb "oa.98ent.com/p9/operator-game/rpc/pb/operator_game"

	"github.com/zeromicro/go-zero/core/logx"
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
	// 构建 RPC 请求
	pbReq := &pb.GetGameTagListRequest{
		Page:     int32(req.Page),
		PageSize: int32(req.PageSize),
		Name:     req.Name,
		Status:   req.Status,
	}

	// 调用 RPC 服务
	pbResp, err := l.svcCtx.OperatorGameGrpcClient.GetGameTagServiceClient().GetGameTagList(l.ctx, pbReq)
	if err != nil {
		l.Errorf("GetGameTagList failed: %v", err)
		return nil, err
	}

	// 转换响应数据
	var respList []types.GameTagInfo
	for _, item := range pbResp.Items {
		respList = append(respList, *logic.GameTagProtoToResponse(l.ctx, item))
	}

	return &types.GameTagListResp{
		List:     respList,
		Total:    pbResp.Total,
		Page:     int64(pbResp.Page),
		PageSize: int64(pbResp.PageSize),
	}, nil
}
