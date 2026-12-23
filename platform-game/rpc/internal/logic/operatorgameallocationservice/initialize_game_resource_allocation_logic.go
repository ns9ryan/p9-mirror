package operatorgameallocationservicelogic

import (
	"context"
	"strings"
	"time"

	"github.com/zeromicro/go-zero/core/logx"
	"oa.98ent.com/p9/common/audit"
	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/platform-game/rpc/internal/constant"
	"oa.98ent.com/p9/platform-game/rpc/internal/logic"
	"oa.98ent.com/p9/platform-game/rpc/internal/svc"
	"oa.98ent.com/p9/platform-game/rpc/pb/platform_game"
)

type InitializeGameResourceAllocationLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewInitializeGameResourceAllocationLogic(ctx context.Context, svcCtx *svc.ServiceContext) *InitializeGameResourceAllocationLogic {
	return &InitializeGameResourceAllocationLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// InitializeGameResourceAllocation 初始化分站游戏资源分配
// 逻辑：查出所有游戏，调用 SaveOperatorResourceAllocation 保存分配结果，然后发布到分站
func (l *InitializeGameResourceAllocationLogic) InitializeGameResourceAllocation(in *platform_game.InitializeGameResourceAllocationRequest) (_ *platform_game.InitializeGameResourceAllocationResp, err error) {
	operatorCode := strings.TrimSpace(in.GetOperatorCode())

	// 累计继计结果
	var totalResp = &platform_game.SaveOperatorResourceAllocationResp{
		Total:   0,
		Created: 0,
		Deleted: 0,
		Exist:   0,
		Failed:  0,
	}

	snapshot := &logic.GameOperationSnapshot{TargetID: operatorCode}
	defer audit.Change(l.ctx, l.svcCtx.LogCenterRpc, "game.allocation.initialize", &err, func(error) audit.Operation {
		snapshot.After = map[string]any{
			"operator_code": operatorCode,
			"total":         totalResp.Total,
			"created":       totalResp.Created,
		}
		return snapshot.Operation("game-allocation", err)
	})()

	if operatorCode == "" {
		return &platform_game.InitializeGameResourceAllocationResp{
			Code:    400,
			Message: "operator_code is empty",
		}, nil
	}

	l.Infof("[InitializeGameResourceAllocation] start initializing: operator_code=%s", operatorCode)

	if l.svcCtx == nil || l.svcCtx.DAOManager == nil {
		l.Errorf("[InitializeGameResourceAllocation] database not available")
		return &platform_game.InitializeGameResourceAllocationResp{
			Code:    500,
			Message: "database not available",
		}, nil
	}
	claims := ctxdata.ClaimsFromCtx(l.ctx)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	ctx = ctxdata.WithClaims(ctx, claims)
	// 获取所有游戏
	games, err := l.svcCtx.DAOManager.Game.GetAllGames(ctx)
	if err != nil {
		l.Errorf("[InitializeGameResourceAllocation] query all games failed: err=%v", err)
		return &platform_game.InitializeGameResourceAllocationResp{
			Code:    500,
			Message: "query games failed: " + err.Error(),
		}, nil
	}

	// 获取所有首页版面
	homepageLayouts, err := l.svcCtx.DAOManager.GameHomepageLayout.GetAllGameHomepageLayouts(ctx)
	if err != nil {
		l.Errorf("[InitializeGameResourceAllocation] query all homepage layouts failed: err=%v", err)
		return &platform_game.InitializeGameResourceAllocationResp{
			Code:    500,
			Message: "query homepage layouts failed: " + err.Error(),
		}, nil
	}

	// 保存游戏资源分配
	if len(games) > 0 {
		gameItems := make([]*platform_game.SaveOperatorResourceAllocationInfo, len(games))
		for i, game := range games {
			gameItems[i] = &platform_game.SaveOperatorResourceAllocationInfo{
				Code:        game.GameCode,
				CheckStatus: 1, // 1 表示分配
			}
		}

		l.Infof("[InitializeGameResourceAllocation] prepared %d games for allocation", len(games))

		// 调用 SaveOperatorResourceAllocation 保存游戏分配结果
		gameReq := &platform_game.SaveOperatorResourceAllocationRequest{
			OperatorCode: operatorCode,
			ResourceType: constant.ResourceTypeGame,
			Items:        gameItems,
		}

		saveLogic := NewSaveOperatorResourceAllocationLogic(ctx, l.svcCtx)
		gameResp, err := saveLogic.SaveOperatorResourceAllocation(gameReq)
		if err != nil {
			l.Errorf("[InitializeGameResourceAllocation] save game allocation failed: err=%v", err)
			return &platform_game.InitializeGameResourceAllocationResp{
				Code:    500,
				Message: "save game allocation failed: " + err.Error(),
			}, nil
		}

		l.Infof("[InitializeGameResourceAllocation] game allocation completed: total=%d, created=%d, exist=%d, failed=%d",
			gameResp.Total, gameResp.Created, gameResp.Exist, gameResp.Failed)

		// 累计游戏资源的统计结果
		totalResp.Total += gameResp.Total
		totalResp.Created += gameResp.Created
		totalResp.Deleted += gameResp.Deleted
		totalResp.Exist += gameResp.Exist
		totalResp.Failed += gameResp.Failed
	} else {
		l.Infof("[InitializeGameResourceAllocation] no games found")
	}

	// 保存首页版面资源分配
	if len(homepageLayouts) > 0 {
		layoutItems := make([]*platform_game.SaveOperatorResourceAllocationInfo, len(homepageLayouts))
		for i, layout := range homepageLayouts {
			layoutItems[i] = &platform_game.SaveOperatorResourceAllocationInfo{
				Code:        layout.Code,
				CheckStatus: 1, // 1 表示分配
			}
		}

		l.Infof("[InitializeGameResourceAllocation] prepared %d homepage layouts for allocation", len(homepageLayouts))

		// 调用 SaveOperatorResourceAllocation 保存首页版面分配结果
		layoutReq := &platform_game.SaveOperatorResourceAllocationRequest{
			OperatorCode: operatorCode,
			ResourceType: constant.ResourceTypeHomepageLayout,
			Items:        layoutItems,
		}

		saveLogic := NewSaveOperatorResourceAllocationLogic(ctx, l.svcCtx)
		layoutResp, err := saveLogic.SaveOperatorResourceAllocation(layoutReq)
		if err != nil {
			l.Errorf("[InitializeGameResourceAllocation] save homepage layout allocation failed: err=%v", err)
			return &platform_game.InitializeGameResourceAllocationResp{
				Code:    500,
				Message: "save homepage layout allocation failed: " + err.Error(),
			}, nil
		}

		l.Infof("[InitializeGameResourceAllocation] homepage layout allocation completed: total=%d, created=%d, exist=%d, failed=%d",
			layoutResp.Total, layoutResp.Created, layoutResp.Exist, layoutResp.Failed)

		// 累计首页版面资源的统计结果
		totalResp.Total += layoutResp.Total
		totalResp.Created += layoutResp.Created
		totalResp.Deleted += layoutResp.Deleted
		totalResp.Exist += layoutResp.Exist
		totalResp.Failed += layoutResp.Failed
	} else {
		l.Infof("[InitializeGameResourceAllocation] no homepage layouts found")
	}
	// 保存完成后，调用 PublishOperatorGameAllocation 发布分配结果
	publishLogic := NewPublishOperatorGameAllocationLogic(ctx, l.svcCtx)
	publishReq := &platform_game.PublishOperatorGameAllocationRequest{
		OperatorCode: operatorCode,
	}

	_, err = publishLogic.PublishOperatorGameAllocation(publishReq)
	if err != nil {
		l.Errorf("[InitializeGameResourceAllocation] publish allocation failed: err=%v", err)
	} else {
		l.Infof("[InitializeGameResourceAllocation] publish allocation completed successfully")
	}

	l.Infof("[InitializeGameResourceAllocation] all allocation completed: total=%d, created=%d, exist=%d, failed=%d",
		totalResp.Total, totalResp.Created, totalResp.Exist, totalResp.Failed)

	return &platform_game.InitializeGameResourceAllocationResp{
		Code:    0,
		Message: "ok",
		Data:    totalResp,
	}, nil
}
