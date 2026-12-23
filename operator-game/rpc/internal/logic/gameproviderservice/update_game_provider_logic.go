package gameproviderservicelogic

import (
	"context"
	"sync"

	"github.com/zeromicro/go-zero/core/logx"
	"oa.98ent.com/p9/common/audit"
	"oa.98ent.com/p9/operator-game/rpc/internal/logic"
	"oa.98ent.com/p9/operator-game/rpc/internal/svc"
	"oa.98ent.com/p9/operator-game/rpc/pb/operator_game"
)

type UpdateGameProviderLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewUpdateGameProviderLogic(ctx context.Context, svcCtx *svc.ServiceContext) *UpdateGameProviderLogic {
	return &UpdateGameProviderLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// 更新游戏供应商
func (l *UpdateGameProviderLogic) UpdateGameProvider(in *operator_game.UpdateGameProviderRequest) (_ *operator_game.UpdateGameProviderResp, err error) {
	if l.svcCtx == nil || l.svcCtx.DAOManager == nil {
		l.Errorf("[RPC UpdateGameProvider] DAO Manager not available")
		return &operator_game.UpdateGameProviderResp{
			Code:    500,
			Message: "DAO Manager not available",
		}, nil
	}

	// 查询原始数据
	originalGP, err := l.svcCtx.DAOManager.GameProvider.GetGameProviderByID(l.ctx, in.Id)
	if err != nil {
		l.Errorf("[RPC UpdateGameProvider] get original provider failed: %v", err)
		return &operator_game.UpdateGameProviderResp{
			Code:    500,
			Message: "failed to get game provider: " + err.Error(),
		}, nil
	}

	// 创建 snapshot，使用 ProviderCode 作为 TargetID
	snapshot := &logic.GameOperationSnapshot{TargetID: originalGP.ProviderCode}
	defer audit.Change(l.ctx, l.svcCtx.LogCenterRpc, "game.provider.update", &err, func(error) audit.Operation {
		return snapshot.Operation("game-provider", err)
	})()

	// 记录修改前的值（只在值实际变化时记录）
	snapshot.Before = map[string]any{}
	if in.SortNo > 0 && in.SortNo != int32(originalGP.SortNo) {
		snapshot.Before["sortNo"] = originalGP.SortNo
	}
	if in.Status > 0 && in.Status != int32(originalGP.Status) {
		snapshot.Before["status"] = originalGP.Status
	}

	// 先处理 SortNo 的链式更新（如果有更新）
	if in.SortNo > 0 && in.SortNo != int32(originalGP.SortNo) {
		oldSortNo := originalGP.SortNo
		newSortNo := int64(in.SortNo)
		l.Infof("[RPC UpdateGameProvider] triggering sort chain update: code=%s, oldSortNo=%d, newSortNo=%d", originalGP.ProviderCode, oldSortNo, newSortNo)

		l.updateSortNoChain(oldSortNo, newSortNo)
	}

	gp, err := l.svcCtx.DAOManager.GameProvider.UpdateGameProvider(l.ctx, in.Id, int64(in.SortNo), int64(in.Status))
	if err != nil {
		l.Errorf("[RPC UpdateGameProvider] update failed: %v", err)
		return &operator_game.UpdateGameProviderResp{
			Code:    500,
			Message: "failed to update game provider: " + err.Error(),
		}, nil
	}

	// 记录修改后的值，字段要与Before一致
	snapshot.After = map[string]any{}
	if in.SortNo > 0 && in.SortNo != int32(originalGP.SortNo) {
		snapshot.After["sortNo"] = gp.SortNo
	}
	if in.Status > 0 && in.Status != int32(originalGP.Status) {
		snapshot.After["status"] = gp.Status
	}
	channel, _ := l.svcCtx.DAOManager.GameChannel.GetGameChannelByCode(l.ctx, gp.ChannelCode)
	channelName := ""
	if channel != nil {
		channelName = channel.Name
	}
	return &operator_game.UpdateGameProviderResp{
		Code:    0,
		Message: "ok",
		Data: &operator_game.ProviderInfo{
			Id:           gp.ID,
			ProviderCode: gp.ProviderCode,
			Abbreviation: gp.Abbreviation,
			ProviderName: gp.Name,
			ChannelName:  channelName,
			Settings: &operator_game.GameProviderSettings{
				AllowedCountries: gp.Settings.AllowedCountries,
				BlockedCountries: gp.Settings.BlockedCountries,
			},
			LogoUrl:   gp.LogoURL,
			SortNo:    int32(gp.SortNo),
			Status:    int32(gp.Status),
			CreatedAt: gp.CreatedAt.UnixMilli(),
			UpdatedAt: gp.UpdatedAt.UnixMilli(),
			UserCode:  gp.UserCode,
			UserName:  gp.UserName,
		},
	}, nil
}

// updateSortNoChain 处理 SortNo 变更时的链式更新
// 当游戏供应商的 SortNo 从 oldSortNo 更新为 newSortNo 时，中间的供应商需要向下移动
// 例如：oldSortNo=4, newSortNo=6，则 sortNo=5,6 的供应商需要分别变为 4,5
func (l *UpdateGameProviderLogic) updateSortNoChain(oldSortNo int64, newSortNo int64) {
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

	// 查询需要更新的供应商（更新完会更新当前供应商，不需要排除当前供应商）
	providersToUpdate, err := l.svcCtx.DAOManager.GameProvider.GetGameProvidersBySortNoRange(ctx, minSortNo, maxSortNo)

	if err != nil {
		l.Errorf("[updateSortNoChain] query providers failed: %v", err)
		return
	}

	if len(providersToUpdate) == 0 {
		l.Infof("[updateSortNoChain] no providers need to update")
		return
	}

	l.Infof("[updateSortNoChain] found %d providers to update", len(providersToUpdate))

	// 准备更新任务
	type updateTask struct {
		id      int64
		oldSort int64
		newSort int64
	}

	var tasks []updateTask
	if newSortNo > oldSortNo {
		// 向下移动
		for _, p := range providersToUpdate {
			tasks = append(tasks, updateTask{
				id:      p.ID,
				oldSort: p.SortNo,
				newSort: p.SortNo - 1,
			})
		}
	} else {
		// 向上移动
		for _, p := range providersToUpdate {
			tasks = append(tasks, updateTask{
				id:      p.ID,
				oldSort: p.SortNo,
				newSort: p.SortNo + 1,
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
				_, err := l.svcCtx.DAOManager.GameProvider.UpdateGameProviderSortNo(ctx, task.id, task.newSort)
				if err != nil {
					l.Errorf("[updateSortNoChain] worker=%d failed to update provider id=%d to sortNo=%d: %v", workerID, task.id, task.newSort, err)
				} else {
					l.Infof("[updateSortNoChain] worker=%d successfully updated provider id=%d to sortNo=%d", workerID, task.id, task.newSort)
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
