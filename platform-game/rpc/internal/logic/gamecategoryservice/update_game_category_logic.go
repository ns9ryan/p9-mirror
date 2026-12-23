package gamecategoryservicelogic

import (
	"context"
	"sync"
	"time"

	"github.com/zeromicro/go-zero/core/logx"
	"oa.98ent.com/p9/common/audit"
	"oa.98ent.com/p9/platform-game/rpc/internal/constant"
	"oa.98ent.com/p9/platform-game/rpc/internal/logic"
	"oa.98ent.com/p9/platform-game/rpc/internal/svc"
	"oa.98ent.com/p9/platform-game/rpc/pb/platform_game"
)

type UpdateGameCategoryLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewUpdateGameCategoryLogic(ctx context.Context, svcCtx *svc.ServiceContext) *UpdateGameCategoryLogic {
	return &UpdateGameCategoryLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// 更新游戏分类
func (l *UpdateGameCategoryLogic) UpdateGameCategory(in *platform_game.UpdateGameCategoryRequest) (_ *platform_game.UpdateGameCategoryResp, err error) {
	var snapshot *logic.GameOperationSnapshot
	defer func() {
		if snapshot != nil {
			audit.Change(l.ctx, l.svcCtx.LogCenterRpc, "game.category.update", &err, func(error) audit.Operation {
				return snapshot.Operation("game-category", err)
			})()
		}
	}()

	l.Infof("[RPC UpdateGameCategory] received request: id=%d", in.Id)

	if l.svcCtx == nil || l.svcCtx.DAOManager == nil {
		l.Errorf("[RPC UpdateGameCategory] DAO Manager not available")
		return &platform_game.UpdateGameCategoryResp{
			Code:    constant.CodeInternalError,
			Message: "DAO Manager not available",
		}, nil
	}

	// 查询当前分类数据
	categoryRecord, err := l.svcCtx.DAOManager.GameCategory.GetGameCategoryByID(l.ctx, in.Id)
	if err != nil {
		l.Errorf("[RPC UpdateGameCategory] failed to get category: %v", err)
		return &platform_game.UpdateGameCategoryResp{
			Code:    constant.CodeInternalError,
			Message: err.Error(),
		}, nil
	}

	// 创建 snapshot，使用 CategoryCode 作为 TargetID
	snapshot = &logic.GameOperationSnapshot{TargetID: categoryRecord.CategoryCode}
	// 记录原始数据（只记录被修改的字段，且值应有变化）
	snapshot.Before = map[string]any{}
	if in.Status > 0 && in.Status != int32(categoryRecord.Status) {
		snapshot.Before["status"] = categoryRecord.Status
	}
	if in.SortNo > 0 && in.SortNo != int32(categoryRecord.SortNo) {
		snapshot.Before["sortNo"] = categoryRecord.SortNo
	}

	// 先处理 SortNo 的链式更新（如果有更新）
	if in.SortNo > 0 && in.SortNo != int32(categoryRecord.SortNo) {
		oldSortNo := categoryRecord.SortNo
		newSortNo := int64(in.SortNo)
		l.Infof("[RPC UpdateGameCategory] triggering sort chain update: code=%s, oldSortNo=%d, newSortNo=%d", categoryRecord.CategoryCode, oldSortNo, newSortNo)

		l.updateSortNoChain(oldSortNo, newSortNo)
	}

	updateOne := l.svcCtx.DB.GameCategory.UpdateOneID(in.Id)
	if in.SortNo > 0 && in.SortNo != int32(categoryRecord.SortNo) {
		updateOne = updateOne.SetSortNo(int64(in.SortNo))
	}
	if in.Status > 0 && in.Status != int32(categoryRecord.Status) {
		updateOne = updateOne.SetStatus(int64(in.Status))
	}
	updateOne = updateOne.SetUpdatedAt(time.Now())
	// 执行更新
	_, err = updateOne.Save(l.ctx)
	if err != nil {
		return &platform_game.UpdateGameCategoryResp{
			Code:    constant.CodeInternalError,
			Message: err.Error(),
		}, nil
	}

	// 记录修改后的数据，字段要与Before一致
	snapshot.After = map[string]any{}
	if in.Status > 0 && in.Status != int32(categoryRecord.Status) {
		snapshot.After["status"] = in.Status
	}
	if in.SortNo > 0 && in.SortNo != int32(categoryRecord.SortNo) {
		snapshot.After["sortNo"] = in.SortNo
	}

	// // 如果需要强制踢线且状态变更为停用，发送 kafka 事件
	// if in.ForceLogout && in.Status == 2 && oldStatus != 2 {
	// 	go func() {
	// 		// TODO
	// 		sendErr := utils.SendForceQuitEvent(context.Background(), l.svcCtx.Config.Kafka.Brokers, nil)
	// 		if sendErr != nil {
	// 			l.Errorf("[RPC UpdateGameCategory] failed to send force-quit event for category id=%d: %v", categoryRecord.ID, sendErr)
	// 		}
	// 	}()
	// }

	return &platform_game.UpdateGameCategoryResp{
		Code:    constant.CodeSuccess,
		Message: "ok",
	}, nil
}

// updateSortNoChain 处理 SortNo 变更时的链式更新
// 当游戏分类的 SortNo 从 oldSortNo 更新为 newSortNo 时，中间的分类需要向下移动
// 例如：oldSortNo=4, newSortNo=6，则 sortNo=5,6 的分类需要分别变为 4,5
func (l *UpdateGameCategoryLogic) updateSortNoChain(oldSortNo int64, newSortNo int64) {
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

	// 查询需要更新的分类（更新完会更新当前分类，不需要排除当前分类）
	categoriesToUpdate, err := l.svcCtx.DAOManager.GameCategory.GetGameCategoryBySortNoRange(ctx, minSortNo, maxSortNo)

	if err != nil {
		l.Errorf("[updateSortNoChain] query categories failed: %v", err)
		return
	}

	if len(categoriesToUpdate) == 0 {
		l.Infof("[updateSortNoChain] no categories need to update")
		return
	}

	l.Infof("[updateSortNoChain] found %d categories to update", len(categoriesToUpdate))

	// 准备更新任务
	type updateTask struct {
		id      int64
		oldSort int64
		newSort int64
	}

	var tasks []updateTask
	if newSortNo > oldSortNo {
		// 向下移动
		for _, c := range categoriesToUpdate {
			tasks = append(tasks, updateTask{
				id:      c.ID,
				oldSort: c.SortNo,
				newSort: c.SortNo - 1,
			})
		}
	} else {
		// 向上移动
		for _, c := range categoriesToUpdate {
			tasks = append(tasks, updateTask{
				id:      c.ID,
				oldSort: c.SortNo,
				newSort: c.SortNo + 1,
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
				l.svcCtx.DAOManager.GameCategory.UpdateGameCategorySortNo(ctx, task.id, task.newSort)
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
