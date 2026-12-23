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

func (l *GameHomepageLayoutGetLogic) GameHomepageLayoutGet(req *types.GameHomepageLayoutGetReq) (resp *types.GameHomepageLayoutResp, err error) {
	// 构建 RPC 请求
	pbReq := &pb.GetGameHomepageLayoutRequest{
		Id: req.ID,
	}

	// 调用 RPC 服务
	pbResp, err := l.svcCtx.OperatorGameGrpcClient.GetGameHomepageLayoutServiceClient().GetGameHomepageLayout(l.ctx, pbReq)
	if err != nil {
		l.Errorf("GetGameHomepageLayout failed: %v", err)
		return nil, err
	}

	// 转换响应数据
	return logic.GameHomepageLayoutProtoToResponse(l.ctx, pbResp.Data), nil
}
