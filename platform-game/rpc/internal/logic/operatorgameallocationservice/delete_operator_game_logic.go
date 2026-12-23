package operatorgameallocationservicelogic

import (
	"context"

	"oa.98ent.com/p9/common/audit"
	"oa.98ent.com/p9/platform-game/rpc/internal/logic"
	"oa.98ent.com/p9/platform-game/rpc/internal/svc"
	"oa.98ent.com/p9/platform-game/rpc/pb/platform_game"

	"github.com/zeromicro/go-zero/core/logx"
)

type DeleteOperatorGameLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewDeleteOperatorGameLogic(ctx context.Context, svcCtx *svc.ServiceContext) *DeleteOperatorGameLogic {
	return &DeleteOperatorGameLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// 根据opcode删除分站游戏分配
func (l *DeleteOperatorGameLogic) DeleteOperatorGame(in *platform_game.DeleteOperatorGameRequest) (_ *platform_game.DeleteOperatorGameResp, err error) {
	var affected int64

	snapshot := &logic.GameOperationSnapshot{TargetID: in.OperatorCode}
	defer audit.Change(l.ctx, l.svcCtx.LogCenterRpc, "game.allocation.delete", &err, func(error) audit.Operation {
		snapshot.After = map[string]any{"operator_code": in.OperatorCode, "affected": affected}
		return snapshot.Operation("game-allocation", err)
	})()

	affectCount, err := l.svcCtx.DAOManager.OperatorGameAllocation.DeleteByOperatorCode(l.ctx, in.OperatorCode)
	affected = int64(affectCount)
	if err != nil {
		return nil, err
	}
	l.Infof("deleted operator resource allocations by operator_code: %s, affected: %d", in.OperatorCode, affected)

	return &platform_game.DeleteOperatorGameResp{}, nil
}
