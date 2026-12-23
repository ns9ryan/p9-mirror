// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package operator

import (
	"context"
	"time"

	"oa.98ent.com/p9/platform-game/rpc/pb/platform_game"
	"oa.98ent.com/p9/platform-operator/api/internal/svc"
	"oa.98ent.com/p9/platform-operator/api/internal/types"
	"oa.98ent.com/p9/platform-operator/rpc/pb/platformoperatorrpc/operatorpb"

	"github.com/zeromicro/go-zero/core/logx"
)

type PublishOperatorLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewPublishOperatorLogic(ctx context.Context, svcCtx *svc.ServiceContext) *PublishOperatorLogic {
	return &PublishOperatorLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

// PublishOperator 发布分站
func (l *PublishOperatorLogic) PublishOperator(req *types.PublishOperatorRequest) (resp *types.PublishOperatorResponse, err error) {
	// 发布分站
	_, err = l.svcCtx.OperatorRpc.Publish(
		l.ctx,
		&operatorpb.PublishOperatorRequest{
			Id: req.Id, // 分站ID
		},
	)
	if err != nil {
		return nil, err
	}
	// 异步处理游戏初始化
	go func() {
		time.Sleep(2 * time.Second)
		l.Infof("[PublishOperator] start async game initialization for operator ID %d", req.Id)
		ctx := context.Background()
		// 获取最新的分站信息
		operatorResp, err := l.svcCtx.OperatorRpc.Get(
			ctx,
			&operatorpb.GetOperatorRequest{
				Id: req.Id,
			},
		)
		if err != nil {
			l.Errorf("[PublishOperator] get operator failed: err=%v", err)
			return
		}
		operatorCode := operatorResp.GetOperator().GetCode()
		l.Infof("[PublishOperator] operator code: %s", operatorCode)
		_, err = l.svcCtx.GameGrpcClient.GetOperatorGameAllocationServiceClient().InitializeGameResourceAllocation(ctx, &platform_game.InitializeGameResourceAllocationRequest{
			OperatorCode: operatorCode,
		})
		if err != nil {
			l.Errorf("[PublishOperator] publish operator game allocation failed: err=%v, operatorCode=%s", err, operatorCode)
		} else {
			l.Infof("[PublishOperator] publish operator game allocation completed successfully: operatorCode=%s", operatorCode)
		}
	}()

	// 返回发布结果
	return &types.PublishOperatorResponse{}, nil
}
