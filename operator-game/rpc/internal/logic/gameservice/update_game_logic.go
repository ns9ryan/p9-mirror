package gameservicelogic

import (
	"context"
	"sync"

	"github.com/zeromicro/go-zero/core/logx"
	"oa.98ent.com/p9/common/audit"
	"oa.98ent.com/p9/operator-game/rpc/internal/logic"
	"oa.98ent.com/p9/operator-game/rpc/internal/svc"
	"oa.98ent.com/p9/operator-game/rpc/pb/operator_game"
)

type UpdateGameLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewUpdateGameLogic(ctx context.Context, svcCtx *svc.ServiceContext) *UpdateGameLogic {
	return &UpdateGameLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// 更新游戏
func (l *UpdateGameLogic) UpdateGame(in *operator_game.UpdateGameRequest) (_ *operator_game.UpdateGameResp, err error) {
	if l.svcCtx == nil || l.svcCtx.DAOManager == nil {
		l.Errorf("[RPC UpdateGame] DAO Manager not available")
		return &operator_game.UpdateGameResp{
			Code:    500,
			Message: "DAO Manager not available",
		}, nil
	}

	// 查询原始数据
	originalG, err := l.svcCtx.DAOManager.Game.GetGameByID(l.ctx, in.Id)
	if err != nil {
		l.Errorf("[RPC UpdateGame] get original game failed: %v", err)
		return &operator_game.UpdateGameResp{
			Code:    500,
			Message: "failed to get game: " + err.Error(),
		}, nil
	}

	// 创建 snapshot，使用 GameCode 作为 TargetID
	snapshot := &logic.GameOperationSnapshot{TargetID: originalG.GameCode}
	defer audit.Change(l.ctx, l.svcCtx.LogCenterRpc, "game.game.update", &err, func(error) audit.Operation {
		return snapshot.Operation("game", err)
	})()

	// 记录修改前的值（只在值实际变化时记录）
	snapshot.Before = map[string]any{}
	if in.Name != "" && in.Name != originalG.Name {
		snapshot.Before["name"] = originalG.Name
	}
	if in.SortNo > 0 && in.SortNo != int32(originalG.SortNo) {
		snapshot.Before["sortNo"] = originalG.SortNo
	}
	if in.Status > 0 && in.Status != int32(originalG.Status) {
		snapshot.Before["status"] = originalG.Status
	}
	// 先处理 SortNo 的链式更新（如果有更新）
	if in.SortNo > 0 && in.SortNo != int32(originalG.SortNo) {
		oldSortNo := originalG.SortNo
		newSortNo := int64(in.SortNo)
		l.Infof("[RPC UpdateGame] triggering sort chain update: code=%s, oldSortNo=%d, newSortNo=%d", originalG.GameCode, oldSortNo, newSortNo)

		l.updateSortNoChain(oldSortNo, newSortNo)
	}

	g, err := l.svcCtx.DAOManager.Game.UpdateGame(l.ctx, in.Id, in.Name, int64(in.SortNo), int64(in.Status))
	if err != nil {
		l.Errorf("[RPC UpdateGame] update failed: %v", err)
		return &operator_game.UpdateGameResp{
			Code:    500,
			Message: "failed to update game: " + err.Error(),
		}, nil
	}

	// 记录修改后的值，字段要与Before一致
	snapshot.After = map[string]any{}
	if in.Name != "" && in.Name != originalG.Name {
		snapshot.After["name"] = g.Name
	}
	if in.SortNo > 0 && in.SortNo != int32(originalG.SortNo) {
		snapshot.After["sortNo"] = g.SortNo
	}
	if in.Status > 0 && in.Status != int32(originalG.Status) {
		snapshot.After["status"] = g.Status
	}

	return &operator_game.UpdateGameResp{
		Code:    0,
		Message: "ok",
		Data: &operator_game.GameInfo{
			Id:               g.ID,
			GameCode:         g.GameCode,
			Name:             g.Name,
			Status:           int32(g.Status),
			CategoryCode:     g.CategoryCode,
			ProviderCode:     g.ProviderCode,
			ChannelCode:      g.ChannelCode,
			ProviderKey:      g.ProviderKey,
			ImageUrl:         g.ImageURL,
			SortNo:           g.SortNo,
			SupportsEmbed:    g.SupportsEmbed,
			SupportsRedirect: g.SupportsRedirect,
			CreatedAt:        g.CreatedAt.UnixMilli(),
			UpdatedAt:        g.UpdatedAt.UnixMilli(),
		},
	}, nil
}

// updateSortNoChain 处理 SortNo 变更时的链式更新
// 当游戏的 SortNo 从 oldSortNo 更新为 newSortNo 时，中间的游戏需要向下移动
// 例如：oldSortNo=4, newSortNo=6，则 sortNo=5,6 的游戏需要分别变为 4,5
func (l *UpdateGameLogic) updateSortNoChain(oldSortNo int64, newSortNo int64) {
	defer func() {
		if r := recover(); r != nil {
			l.Errorf("[updateSortNoChain] panic occurred: %v", r)
		}
	}()

	ctx := l.ctx

	l.Infof("[updateSortNoChain] start: oldSortNo=%d, newSortNo=%d", oldSortNo, newSortNo)

	// 确定查询范围
	var minSortNo, maxSortNo int64
	if newSortNo > oldSortNo {
		// 向下移动：5,6,... 移动到 4,5,...
		minSortNo = oldSortNo + 1
		maxSortNo = newSortNo
	} else {
		// 向上移动：3,4,... 移动到 4,5,...
		minSortNo = newSortNo
		maxSortNo = oldSortNo - 1
	}

	// 查询需要更新的游戏（更新完会更新当前游戏，不需要排除当前游戏）
	gamesToUpdate, err := l.svcCtx.DAOManager.Game.GetGamesBySortNoRange(ctx, minSortNo, maxSortNo)

	if err != nil {
		l.Errorf("[updateSortNoChain] query games failed: %v", err)
		return
	}

	if len(gamesToUpdate) == 0 {
		l.Infof("[updateSortNoChain] no games need to update")
		return
	}

	l.Infof("[updateSortNoChain] found %d games to update", len(gamesToUpdate))

	// 准备更新任务
	type updateTask struct {
		id      int64
		oldSort int64
		newSort int64
	}

	var tasks []updateTask
	if newSortNo > oldSortNo {
		// 向下移动
		for _, g := range gamesToUpdate {
			tasks = append(tasks, updateTask{
				id:      g.ID,
				oldSort: g.SortNo,
				newSort: g.SortNo - 1,
			})
		}
	} else {
		// 向上移动
		for _, g := range gamesToUpdate {
			tasks = append(tasks, updateTask{
				id:      g.ID,
				oldSort: g.SortNo,
				newSort: g.SortNo + 1,
			})
		}
	}

	// 使用 worker pool 模式处理并发更新，最大 10 并发
	maxWorkers := 10
	if len(tasks) < maxWorkers {
		maxWorkers = len(tasks)
	}

	l.Infof("[updateSortNoChain] starting %d workers to process %d tasks", maxWorkers, len(tasks))

	taskChan := make(chan updateTask, len(tasks))
	wg := sync.WaitGroup{}

	// 启动 worker goroutine
	for i := 0; i < maxWorkers; i++ {
		wg.Add(1)
		go func(workerID int) {
			defer wg.Done()
			for task := range taskChan {
				_, err := l.svcCtx.DAOManager.Game.UpdateGameSortNo(ctx, task.id, task.newSort)
				if err != nil {
					l.Errorf("[updateSortNoChain] worker=%d failed to update game id=%d to sortNo=%d: %v", workerID, task.id, task.newSort, err)
				} else {
					l.Infof("[updateSortNoChain] worker=%d successfully updated game id=%d to sortNo=%d", workerID, task.id, task.newSort)
				}
			}
		}(i)
	}

	// 分发任务
	for _, task := range tasks {
		taskChan <- task
	}
	close(taskChan)

	// 等待所有任务完成
	wg.Wait()

	l.Infof("[updateSortNoChain] all tasks completed: oldSortNo=%d, newSortNo=%d", oldSortNo, newSortNo)
}
