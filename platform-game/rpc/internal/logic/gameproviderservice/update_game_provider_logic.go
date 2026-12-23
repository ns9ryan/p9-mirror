package gameproviderservicelogic

import (
	"context"
	"sync"
	"time"

	"oa.98ent.com/p9/common/audit"
	"oa.98ent.com/p9/platform-game/rpc/internal/constant"
	"oa.98ent.com/p9/platform-game/rpc/internal/logic"
	"oa.98ent.com/p9/platform-game/rpc/internal/svc"
	"oa.98ent.com/p9/platform-game/rpc/internal/utils"
	platformgame "oa.98ent.com/p9/platform-game/rpc/pb/platform_game"

	"github.com/zeromicro/go-zero/core/logx"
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
func (l *UpdateGameProviderLogic) UpdateGameProvider(in *platformgame.UpdateGameProviderRequest) (_ *platformgame.UpdateGameProviderResp, err error) {
	var snapshot *logic.GameOperationSnapshot
	defer func() {
		if snapshot != nil {
			audit.Change(l.ctx, l.svcCtx.LogCenterRpc, "game.provider.update", &err, func(error) audit.Operation {
				return snapshot.Operation("game-provider", err)
			})()
		}
	}()

	l.Infof("[RPC UpdateGameProvider] received request: id=%d", in.Id)

	if l.svcCtx == nil || l.svcCtx.DAOManager == nil {
		l.Errorf("[RPC UpdateGameProvider] DAO Manager not available")
		return &platformgame.UpdateGameProviderResp{
			Code:    constant.CodeInternalError,
			Message: "DAO Manager not available",
			Data:    nil,
		}, nil
	}

	// 查询当前供应商数据
	providerRecord, err := l.svcCtx.DAOManager.GameProvider.GetGameProviderByID(l.ctx, in.Id)
	if err != nil {
		l.Errorf("[RPC UpdateGameProvider] failed to get provider: %v", err)
		return &platformgame.UpdateGameProviderResp{
			Code:    constant.CodeInternalError,
			Message: err.Error(),
		}, nil
	}

	// 创建 snapshot，使用 ProviderCode 作为 TargetID
	snapshot = &logic.GameOperationSnapshot{TargetID: providerRecord.ProviderCode}
	oldStatus := providerRecord.Status
	// 记录原始数据（只记录被修改的字段，且值应有变化）
	snapshot.Before = map[string]any{}
	if in.Status > 0 && in.Status != int32(oldStatus) {
		snapshot.Before["status"] = oldStatus
	}
	if in.SortNo > 0 && in.SortNo != int32(providerRecord.SortNo) {
		snapshot.Before["sortNo"] = providerRecord.SortNo
	}
	if in.LogoUrl != "" && in.LogoUrl != providerRecord.LogoURL {
		snapshot.Before["logoUrl"] = providerRecord.LogoURL
	}
	if in.Settings != nil && !utils.EqualJSON(in.Settings, providerRecord.Settings) {
		snapshot.Before["settings"] = providerRecord.Settings
	}

	// 先处理 SortNo 的链式更新（如果有更新）
	if in.SortNo > 0 && in.SortNo != int32(providerRecord.SortNo) {
		oldSortNo := providerRecord.SortNo
		newSortNo := int64(in.SortNo)
		l.Infof("[RPC UpdateGameProvider] triggering sort chain update: code=%s, oldSortNo=%d, newSortNo=%d", providerRecord.ProviderCode, oldSortNo, newSortNo)

		l.updateSortNoChain(oldSortNo, newSortNo)
	}

	updateOne := l.svcCtx.DB.GameProvider.UpdateOneID(in.Id)
	if in.SortNo > 0 {
		updateOne = updateOne.SetSortNo(int64(in.SortNo))
	}
	if in.Status > 0 {
		updateOne = updateOne.SetStatus(int64(in.Status))
	}
	if in.LogoUrl != "" {
		updateOne = updateOne.SetLogoURL(in.LogoUrl)
	}
	if in.Settings != nil {
		updateOne = updateOne.SetSettings(in.Settings)
	}
	updateOne = updateOne.SetUpdatedAt(time.Now())
	// 执行更新
	updatedProvider, err := updateOne.Save(l.ctx)
	if err != nil {
		return &platformgame.UpdateGameProviderResp{
			Code:    constant.CodeInternalError,
			Message: err.Error(),
		}, nil
	}

	snapshot.After = map[string]any{}
	if in.Status > 0 && in.Status != int32(oldStatus) {
		snapshot.After["status"] = in.Status
	}
	if in.SortNo > 0 && in.SortNo != int32(providerRecord.SortNo) {
		snapshot.After["sortNo"] = in.SortNo
	}
	if in.LogoUrl != "" && in.LogoUrl != providerRecord.LogoURL {
		snapshot.After["logoUrl"] = in.LogoUrl
	}
	if in.Settings != nil && !utils.EqualJSON(in.Settings, providerRecord.Settings) {
		snapshot.After["settings"] = in.Settings
	}

	channelName := ""
	channel, err := l.svcCtx.DAOManager.GameChannel.GetGameChannelByCode(l.ctx, updatedProvider.ChannelCode)
	if err != nil {
		l.Errorf("[RPC UpdateGameProvider] get channel by code failed: %v", err)
	}
	if err == nil && channel != nil {
		channelName = channel.Name
	}

	// // 如果需要强制踢线且状态变更为停用，发送 kafka 事件
	// if in.ForceLogout && in.Status == 2 && oldStatus != 2 {
	// 	go func() {
	// 		// TODO
	// 		sendErr := utils.SendForceQuitEvent(context.Background(), l.svcCtx.Config.Kafka.Brokers, nil)
	// 		if sendErr != nil {
	// 			l.Errorf("[RPC UpdateGameProvider] failed to send force-quit event for provider id=%d: %v", providerRecord.ID, sendErr)
	// 		}
	// 	}()
	// }

	return &platformgame.UpdateGameProviderResp{
		Code:    constant.CodeSuccess,
		Message: "ok",
		Data:    logic.ProviderModelToProto(updatedProvider, channelName),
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
				err := l.svcCtx.DAOManager.GameProvider.UpdateGameProviderSortNo(ctx, task.id, task.newSort)
				if err != nil {
					l.Errorf("[updateSortNoChain] worker=%d failed to update provider id=%d to sortNo=%d: %v", workerID, task.id, task.newSort, err)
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
