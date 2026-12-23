package gameservicelogic

import (
	"context"
	"sync"
	"time"

	"oa.98ent.com/p9/common/audit"
	"oa.98ent.com/p9/platform-game/rpc/internal/constant"
	"oa.98ent.com/p9/platform-game/rpc/internal/logic"
	"oa.98ent.com/p9/platform-game/rpc/internal/svc"
	platformgame "oa.98ent.com/p9/platform-game/rpc/pb/platform_game"

	"github.com/zeromicro/go-zero/core/logx"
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
func (l *UpdateGameLogic) UpdateGame(in *platformgame.UpdateGameRequest) (_ *platformgame.UpdateGameResp, err error) {
	var snapshot *logic.GameOperationSnapshot
	defer func() {
		if snapshot != nil {
			audit.Change(l.ctx, l.svcCtx.LogCenterRpc, "game.game.update", &err, func(error) audit.Operation {
				return snapshot.Operation("game", err)
			})()
		}
	}()

	l.Infof("[RPC UpdateGame] received request: id=%d", in.Id)

	if l.svcCtx == nil || l.svcCtx.DAOManager == nil {
		return &platformgame.UpdateGameResp{
			Code:    constant.CodeInternalError,
			Message: "DAO Manager not available",
		}, nil
	}

	// 查询当前游戏数据
	gameRecord, err := l.svcCtx.DAOManager.Game.GetGameByID(l.ctx, in.Id)
	if err != nil {
		l.Errorf("[RPC UpdateGame] failed to get game: %v", err)
		return &platformgame.UpdateGameResp{
			Code:    constant.CodeInternalError,
			Message: err.Error(),
		}, nil
	}

	// 创建 snapshot，使用 GameCode 作为 TargetID
	snapshot = &logic.GameOperationSnapshot{TargetID: gameRecord.GameCode}
	// 记录原始数据（只记录被修改的字段，且值应有变化）
	snapshot.Before = map[string]any{}
	if in.Name != "" && in.Name != gameRecord.Name {
		snapshot.Before["name"] = gameRecord.Name
	}
	if in.Status > 0 && in.Status != int32(gameRecord.Status) {
		snapshot.Before["status"] = gameRecord.Status
	}
	if in.SortNo > 0 && in.SortNo != int32(gameRecord.SortNo) {
		snapshot.Before["sortNo"] = gameRecord.SortNo
	}
	if in.ImageUrl != "" && in.ImageUrl != gameRecord.ImageURL {
		snapshot.Before["imageUrl"] = gameRecord.ImageURL
	}
	if in.SupportsEmbed != 0 && (in.SupportsEmbed == 1) != gameRecord.SupportsEmbed {
		snapshot.Before["supportsEmbed"] = gameRecord.SupportsEmbed
	}
	if in.SupportsRedirect != 0 && (in.SupportsRedirect == 1) != gameRecord.SupportsRedirect {
		snapshot.Before["supportsRedirect"] = gameRecord.SupportsRedirect
	}

	// 先处理 SortNo 的链式更新（如果有更新）
	if in.SortNo > 0 && in.SortNo != int32(gameRecord.SortNo) {
		oldSortNo := gameRecord.SortNo
		newSortNo := int64(in.SortNo)
		l.Infof("[RPC UpdateGame] triggering sort chain update: code=%s, oldSortNo=%d, newSortNo=%d", gameRecord.GameCode, oldSortNo, newSortNo)

		l.updateSortNoChain(oldSortNo, newSortNo)
	}

	updateOne := l.svcCtx.DB.Game.UpdateOneID(in.Id)

	if in.Name != "" && in.Name != gameRecord.Name {
		updateOne = updateOne.SetName(in.Name)
	}
	if in.SortNo > 0 && in.SortNo != int32(gameRecord.SortNo) {
		updateOne = updateOne.SetSortNo(int64(in.SortNo))
	}
	if in.Status > 0 && in.Status != int32(gameRecord.Status) {
		updateOne = updateOne.SetStatus(int64(in.Status))
	}
	if in.ImageUrl != "" && in.ImageUrl != gameRecord.ImageURL {
		updateOne = updateOne.SetImageURL(in.ImageUrl)
	}
	if in.SupportsEmbed != 0 && (in.SupportsEmbed == 1) != gameRecord.SupportsEmbed {
		updateOne = updateOne.SetSupportsEmbed(in.SupportsEmbed == 1)
	}
	if in.SupportsRedirect != 0 && (in.SupportsRedirect == 1) != gameRecord.SupportsRedirect {
		updateOne = updateOne.SetSupportsRedirect(in.SupportsRedirect == 1)
	}
	updateOne = updateOne.SetUpdatedAt(time.Now())
	// 执行更新
	_, err = updateOne.Save(l.ctx)
	if err != nil {
		return &platformgame.UpdateGameResp{
			Code:    constant.CodeInternalError,
			Message: err.Error(),
		}, nil
	}

	// 记录修改后的数据，字段要与Before一致
	snapshot.After = map[string]any{}
	if in.Name != "" && in.Name != gameRecord.Name {
		snapshot.After["name"] = in.Name
	}
	if in.Status > 0 && in.Status != int32(gameRecord.Status) {
		snapshot.After["status"] = in.Status
	}
	if in.SortNo > 0 && in.SortNo != int32(gameRecord.SortNo) {
		snapshot.After["sortNo"] = in.SortNo
	}
	if in.ImageUrl != "" && in.ImageUrl != gameRecord.ImageURL {
		snapshot.After["imageUrl"] = in.ImageUrl
	}
	if in.SupportsEmbed != 0 && (in.SupportsEmbed == 1) != gameRecord.SupportsEmbed {
		snapshot.After["supportsEmbed"] = in.SupportsEmbed == 1
	}
	if in.SupportsRedirect != 0 && (in.SupportsRedirect == 1) != gameRecord.SupportsRedirect {
		snapshot.After["supportsRedirect"] = in.SupportsRedirect == 1
	}

	// var oldStatus = gameRecord.Status

	// // 如果需要强制踢线且状态变更为停用，发送 kafka 事件
	// if in.ForceLogout && in.Status == 2 && oldStatus != 2 {
	// 	go func() {
	// 		l.Infof("[RPC UpdateGame] sending force-quit event for game id=%d", gameRecord.ID)
	// 		forceQuit := utils.ForceQuitEvent{
	// 			Basis:   utils.KafkaPayloadBasis{Stage: 0, Producer: "platform-game-rpc"},
	// 			Scope:   constant.ScopeGame,
	// 			GameIDs: []int64{gameRecord.ID},
	// 			QuitAt:  time.Now(),
	// 		}
	// 		l.Infof("[RPC UpdateGame] sending force-quit event json: %s", utils.JSON(forceQuit))
	// 		sendErr := utils.SendForceQuitEvent(context.Background(), l.svcCtx.Config.Kafka.Brokers, &forceQuit)
	// 		if sendErr != nil {
	// 			l.Errorf("[RPC UpdateGame] failed to send force-quit event for game id=%d: %v", gameRecord.ID, sendErr)
	// 		}
	// 	}()
	// }

	return &platformgame.UpdateGameResp{
		Code:    constant.CodeSuccess,
		Message: "ok",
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
				l.svcCtx.DAOManager.Game.UpdateGameSortNo(ctx, task.id, task.newSort)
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
