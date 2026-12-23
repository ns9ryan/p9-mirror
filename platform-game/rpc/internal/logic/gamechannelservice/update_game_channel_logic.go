package gamechannelservicelogic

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

type UpdateGameChannelLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewUpdateGameChannelLogic(ctx context.Context, svcCtx *svc.ServiceContext) *UpdateGameChannelLogic {
	return &UpdateGameChannelLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// 更新游戏渠道
func (l *UpdateGameChannelLogic) UpdateGameChannel(in *platformgame.UpdateGameChannelRequest) (_ *platformgame.UpdateGameChannelResp, err error) {
	var snapshot *logic.GameOperationSnapshot
	defer func() {
		if snapshot != nil {
			audit.Change(l.ctx, l.svcCtx.LogCenterRpc, "game.channel.update", &err, func(error) audit.Operation {
				return snapshot.Operation("game-channel", err)
			})()
		}
	}()

	l.Infof("[RPC UpdateGameChannel] received request: id=%d", in.Id)

	if l.svcCtx == nil || l.svcCtx.DAOManager == nil {
		return &platformgame.UpdateGameChannelResp{
			Code:    constant.CodeInternalError,
			Message: "DAO Manager not available",
		}, nil
	}

	// 查询当前渠道数据
	channelRecord, err := l.svcCtx.DAOManager.GameChannel.GetGameChannelByID(l.ctx, in.Id)
	if err != nil {
		l.Errorf("[RPC UpdateGameChannel] failed to get channel: %v", err)
		return &platformgame.UpdateGameChannelResp{
			Code:    constant.CodeInternalError,
			Message: err.Error(),
		}, nil
	}

	// 创建 snapshot，使用 ChannelCode 作为 TargetID
	snapshot = &logic.GameOperationSnapshot{TargetID: channelRecord.ChannelCode}
	// 记录原始数据（只记录被修改的字段，且值应有变化）
	snapshot.Before = map[string]any{}
	if in.Status > 0 && in.Status != int32(channelRecord.Status) {
		snapshot.Before["status"] = channelRecord.Status
	}
	if in.SortNo > 0 && in.SortNo != int32(channelRecord.SortNo) {
		snapshot.Before["sortNo"] = channelRecord.SortNo
	}

	// 先处理 SortNo 的链式更新（如果有更新）
	if in.SortNo > 0 && in.SortNo != int32(channelRecord.SortNo) {
		oldSortNo := channelRecord.SortNo
		newSortNo := int64(in.SortNo)
		l.Infof("[RPC UpdateGameChannel] triggering sort chain update: code=%s, oldSortNo=%d, newSortNo=%d", channelRecord.ChannelCode, oldSortNo, newSortNo)

		l.updateSortNoChain(oldSortNo, newSortNo)
	}

	updateOne := l.svcCtx.DB.GameChannel.UpdateOneID(in.Id)
	if in.SortNo > 0 && in.SortNo != int32(channelRecord.SortNo) {
		updateOne = updateOne.SetSortNo(int64(in.SortNo))
	}
	if in.Status > 0 && in.Status != int32(channelRecord.Status) {
		updateOne = updateOne.SetStatus(int64(in.Status))
	}
	updateOne = updateOne.SetUpdatedAt(time.Now())
	// 执行更新
	updatedChannel, err := updateOne.Save(l.ctx)
	if err != nil {
		return &platformgame.UpdateGameChannelResp{
			Code:    constant.CodeInternalError,
			Message: err.Error(),
		}, nil
	}

	// 记录修改后的数据，字段要与Before一致
	snapshot.After = map[string]any{}
	if in.Status > 0 && in.Status != int32(channelRecord.Status) {
		snapshot.After["status"] = in.Status
	}
	if in.SortNo > 0 && in.SortNo != int32(channelRecord.SortNo) {
		snapshot.After["sortNo"] = in.SortNo
	}

	var oldStatus = channelRecord.Status

	// 如果需要强制踢线且状态变更为停用，发送 kafka 事件
	if in.ForceLogout && in.Status == 2 && oldStatus != 2 {
		go func() {
			// TODO
			sendErr := utils.SendForceQuitEvent(context.Background(), l.svcCtx.Config.Kafka.Brokers, nil)
			if sendErr != nil {
				l.Errorf("[RPC UpdateGameChannel] failed to send force-quit event for channel id=%d: %v", channelRecord.ID, sendErr)
			}
		}()
	}

	return &platformgame.UpdateGameChannelResp{
		Code:    constant.CodeSuccess,
		Message: "ok",
		Data:    logic.ChannelModelToProto(l.ctx, l.svcCtx.DAOManager.GameChannel, l.svcCtx.DAOManager.GameCategory, updatedChannel),
	}, nil
}

// updateSortNoChain 处理 SortNo 变更时的链式更新
// 当游戏渠道的 SortNo 从 oldSortNo 更新为 newSortNo 时，中间的渠道需要向下移动
// 例如：oldSortNo=4, newSortNo=6，则 sortNo=5,6 的渠道需要分别变为 4,5
func (l *UpdateGameChannelLogic) updateSortNoChain(oldSortNo int64, newSortNo int64) {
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

	// 查询需要更新的渠道（更新完会更新当前渠道，不需要排除当前渠道）
	channelsToUpdate, err := l.svcCtx.DAOManager.GameChannel.GetGameChannelBySortNoRange(ctx, minSortNo, maxSortNo)

	if err != nil {
		l.Errorf("[updateSortNoChain] query channels failed: %v", err)
		return
	}

	if len(channelsToUpdate) == 0 {
		l.Infof("[updateSortNoChain] no channels need to update")
		return
	}

	l.Infof("[updateSortNoChain] found %d channels to update", len(channelsToUpdate))

	// 准备更新任务
	type updateTask struct {
		id      int64
		oldSort int64
		newSort int64
	}

	var tasks []updateTask
	if newSortNo > oldSortNo {
		// 向下移动
		for _, c := range channelsToUpdate {
			tasks = append(tasks, updateTask{
				id:      c.ID,
				oldSort: c.SortNo,
				newSort: c.SortNo - 1,
			})
		}
	} else {
		// 向上移动
		for _, c := range channelsToUpdate {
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
				err := l.svcCtx.DAOManager.GameChannel.UpdateGameChannelSortNo(ctx, task.id, task.newSort)
				if err != nil {
					l.Errorf("[updateSortNoChain] worker=%d failed to update channel id=%d to sortNo=%d: %v", workerID, task.id, task.newSort, err)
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
