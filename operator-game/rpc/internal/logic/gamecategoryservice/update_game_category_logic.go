package gamecategoryservicelogic

import (
	"context"
	"sync"

	"github.com/zeromicro/go-zero/core/logx"
	"oa.98ent.com/p9/common/audit"
	"oa.98ent.com/p9/operator-game/rpc/internal/logic"
	"oa.98ent.com/p9/operator-game/rpc/internal/svc"
	"oa.98ent.com/p9/operator-game/rpc/pb/operator_game"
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
func (l *UpdateGameCategoryLogic) UpdateGameCategory(in *operator_game.UpdateGameCategoryRequest) (_ *operator_game.UpdateGameCategoryResp, err error) {
	if l.svcCtx == nil || l.svcCtx.DAOManager == nil {
		l.Errorf("[RPC UpdateGameCategory] DAO Manager not available")
		return &operator_game.UpdateGameCategoryResp{
			Code:    500,
			Message: "DAO Manager not available",
		}, nil
	}

	// 查询原始数据
	originalGC, err := l.svcCtx.DAOManager.GameCategory.GetGameCategoryByID(l.ctx, in.Id)
	if err != nil {
		l.Errorf("[RPC UpdateGameCategory] get original category failed: %v", err)
		return &operator_game.UpdateGameCategoryResp{
			Code:    500,
			Message: "failed to get game category: " + err.Error(),
		}, nil
	}

	// 创建 snapshot，使用 CategoryCode 作为 TargetID
	snapshot := &logic.GameOperationSnapshot{TargetID: originalGC.CategoryCode}
	defer audit.Change(l.ctx, l.svcCtx.LogCenterRpc, "game.category.update", &err, func(error) audit.Operation {
		return snapshot.Operation("game-category", err)
	})()

	// 记录修改前的值（只在值实际变化时记录）
	snapshot.Before = map[string]any{}
	if in.SortNo > 0 && in.SortNo != int32(originalGC.SortNo) {
		snapshot.Before["sortNo"] = originalGC.SortNo
	}
	if in.Status > 0 && in.Status != int32(originalGC.Status) {
		snapshot.Before["status"] = originalGC.Status
	}

	// 先处理 SortNo 的链式更新（如果有更新）
	if in.SortNo > 0 && in.SortNo != int32(originalGC.SortNo) {
		oldSortNo := originalGC.SortNo
		newSortNo := int64(in.SortNo)
		l.Infof("[RPC UpdateGameCategory] triggering sort chain update: code=%s, oldSortNo=%d, newSortNo=%d", originalGC.CategoryCode, oldSortNo, newSortNo)

		l.updateSortNoChain(oldSortNo, newSortNo)
	}

	gc, err := l.svcCtx.DAOManager.GameCategory.UpdateGameCategory(l.ctx, in.Id, int64(in.SortNo), int64(in.Status))
	if err != nil {
		l.Errorf("[RPC UpdateGameCategory] update failed: %v", err)
		return &operator_game.UpdateGameCategoryResp{
			Code:    500,
			Message: "failed to update game category: " + err.Error(),
		}, nil
	}

	// 记录修改后的值，字段要与Before一致
	snapshot.After = map[string]any{}
	if in.SortNo > 0 && in.SortNo != int32(originalGC.SortNo) {
		snapshot.After["sortNo"] = gc.SortNo
	}
	if in.Status > 0 && in.Status != int32(originalGC.Status) {
		snapshot.After["status"] = gc.Status
	}

	return &operator_game.UpdateGameCategoryResp{
		Code:    0,
		Message: "ok",
		Data: &operator_game.GameCategoryInfo{
			Id:           gc.ID,
			CategoryCode: gc.CategoryCode,
			Name:         gc.Name,
			NameI18N:     gc.NameI18n,
			SortNo:       int32(gc.SortNo),
			Status:       int32(gc.Status),
			CreatedAt:    gc.CreatedAt.UnixMilli(),
			UpdatedAt:    gc.UpdatedAt.UnixMilli(),
			UserCode:     gc.UserCode,
			UserName:     gc.UserName,
		},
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
	categoriesToUpdate, err := l.svcCtx.DAOManager.GameCategory.GetGameCategoriesBySortNoRange(ctx, minSortNo, maxSortNo)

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
				_, err := l.svcCtx.DAOManager.GameCategory.UpdateGameCategorySortNo(ctx, task.id, task.newSort)
				if err != nil {
					l.Errorf("[updateSortNoChain] worker=%d failed to update category id=%d to sortNo=%d: %v", workerID, task.id, task.newSort, err)
				} else {
					l.Infof("[updateSortNoChain] worker=%d successfully updated category id=%d to sortNo=%d", workerID, task.id, task.newSort)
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
