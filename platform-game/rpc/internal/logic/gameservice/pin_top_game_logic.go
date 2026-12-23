package gameservicelogic

import (
	"context"
	"sync"
	"time"

	"github.com/zeromicro/go-zero/core/logx"
	"oa.98ent.com/p9/common/audit"
	"oa.98ent.com/p9/platform-game/rpc/ent"
	"oa.98ent.com/p9/platform-game/rpc/internal/constant"
	"oa.98ent.com/p9/platform-game/rpc/internal/logic"
	"oa.98ent.com/p9/platform-game/rpc/internal/svc"
	"oa.98ent.com/p9/platform-game/rpc/pb/platform_game"
)

type PinTopGameLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewPinTopGameLogic(ctx context.Context, svcCtx *svc.ServiceContext) *PinTopGameLogic {
	return &PinTopGameLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// 游戏置顶
func (l *PinTopGameLogic) PinTopGame(in *platform_game.PinTopGameRequest) (_ *platform_game.PinTopGameResp, err error) {
	var snapshot *logic.GameOperationSnapshot
	defer func() {
		if snapshot != nil {
			audit.Change(l.ctx, l.svcCtx.LogCenterRpc, "game.game.update", &err, func(error) audit.Operation {
				return snapshot.Operation("game", err)
			})()
		}
	}()

	l.Infof("[RPC PinTopGame] received request: game_code=%s", in.GameCode)

	if l.svcCtx == nil || l.svcCtx.DAOManager == nil {
		return &platform_game.PinTopGameResp{
			Code:    constant.CodeInternalError,
			Message: "DAO Manager not available",
		}, nil
	}

	// 查询要置顶的游戏
	gameRecord, err := l.svcCtx.DAOManager.Game.GetGameByCode(l.ctx, in.GameCode)
	if err != nil {
		l.Errorf("[RPC PinTopGame] failed to get game by code: %v", err)
		return &platform_game.PinTopGameResp{
			Code:    constant.CodeInternalError,
			Message: err.Error(),
		}, nil
	}

	// 创建 snapshot，使用 GameCode 作为 TargetID
	snapshot = &logic.GameOperationSnapshot{TargetID: gameRecord.GameCode}
	// 记录原始数据
	snapshot.Before = map[string]any{"sortNo": gameRecord.SortNo}

	// 获取sort_no最小的第一条记录
	minSortGame, err := l.svcCtx.DAOManager.Game.GetGameByMinSortNo(l.ctx)
	if err != nil {
		l.Errorf("[RPC PinTopGame] failed to get game with min sort_no: %v", err)
		return &platform_game.PinTopGameResp{
			Code:    constant.CodeInternalError,
			Message: err.Error(),
		}, nil
	}
	var newSortNo int64
	// 如果最小sort_no <= 1，则所有游戏重新排序
	if minSortGame.SortNo <= 1 {
		l.Infof("[RPC PinTopGame] min sort_no=%d <= 1, resetting all games", minSortGame.SortNo)

		// 获取所有游戏（按sort_no升序）
		allGames, err := l.svcCtx.DAOManager.Game.GetAllGames(l.ctx)
		if err != nil {
			l.Errorf("[RPC PinTopGame] failed to get all games: %v", err)
			return &platform_game.PinTopGameResp{
				Code:    constant.CodeInternalError,
				Message: err.Error(),
			}, nil
		}

		if len(allGames) == 0 {
			return &platform_game.PinTopGameResp{
				Code:    constant.CodeSuccess,
				Message: "No games found",
			}, nil
		}

		// 重新排序 - 并发处理，最大并发数10
		const maxConcurrency = 10
		semaphore := make(chan struct{}, maxConcurrency)
		var wg sync.WaitGroup
		var mu sync.Mutex
		var hasError bool
		var firstErr error

		for i, game := range allGames {
			wg.Add(1)
			go func(index int64, g *ent.Game) {
				defer wg.Done()
				semaphore <- struct{}{}        // 获取信号量
				defer func() { <-semaphore }() // 释放信号量

				newSortNo := int64(10001 + index)
				_, err := l.svcCtx.DB.Game.UpdateOneID(g.ID).SetSortNo(newSortNo).SetUpdatedAt(time.Now()).Save(l.ctx)
				if err != nil {
					l.Errorf("[RPC PinTopGame] failed to update sort_no for game id=%d: %v", g.ID, err)
					mu.Lock()
					if !hasError {
						hasError = true
						firstErr = err
					}
					mu.Unlock()
				}
			}(int64(i), game)
		}

		wg.Wait()

		if hasError {
			return &platform_game.PinTopGameResp{
				Code:    constant.CodeInternalError,
				Message: firstErr.Error(),
			}, nil
		}
		newSortNo = 10000
	} else {
		// 否则，把当前游戏的sort_no设置为 (最小sort_no - 1)
		newSortNo = minSortGame.SortNo - 1
	}

	l.Infof("[RPC PinTopGame] setting game_code=%s sort_no to %d", in.GameCode, newSortNo)

	_, err = l.svcCtx.DB.Game.UpdateOneID(gameRecord.ID).SetSortNo(newSortNo).SetUpdatedAt(time.Now()).Save(l.ctx)
	if err != nil {
		l.Errorf("[RPC PinTopGame] failed to update game: %v", err)
		return &platform_game.PinTopGameResp{
			Code:    constant.CodeInternalError,
			Message: err.Error(),
		}, nil
	}

	// 记录修改后的数据
	snapshot.After = map[string]any{"sortNo": newSortNo}

	return &platform_game.PinTopGameResp{
		Code:    constant.CodeSuccess,
		Message: "Game " + gameRecord.GameCode + " pinned to top",
	}, nil
}
