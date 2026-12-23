package gametagservicelogic

import (
	"context"
	"sync"

	"oa.98ent.com/p9/common/audit"
	"oa.98ent.com/p9/platform-game/rpc/ent"
	"oa.98ent.com/p9/platform-game/rpc/internal/logic"
	"oa.98ent.com/p9/platform-game/rpc/internal/svc"
	"oa.98ent.com/p9/platform-game/rpc/internal/utils"
	"oa.98ent.com/p9/platform-game/rpc/pb/platform_game"

	"github.com/zeromicro/go-zero/core/logx"
)

type UpdateGameTagLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewUpdateGameTagLogic(ctx context.Context, svcCtx *svc.ServiceContext) *UpdateGameTagLogic {
	return &UpdateGameTagLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// 修改游戏标签
func (l *UpdateGameTagLogic) UpdateGameTag(in *platform_game.UpdateGameTagRequest) (_ *platform_game.UpdateGameTagResp, err error) {
	// 预读现有记录用于审计
	existingTag, _ := l.svcCtx.DAOManager.GameTag.GetGameTagByIDNotDeleted(l.ctx, in.GetId())

	targetID := string(in.GetId())
	if existingTag != nil {
		targetID = existingTag.Name
	}
	snapshot := &logic.GameOperationSnapshot{TargetID: targetID}
	if existingTag != nil {
		// 记录原始数据（只记录被修改的字段，且值应有变化）
		snapshot.Before = map[string]any{}
		if in.GetName() != "" && in.GetName() != existingTag.Name {
			snapshot.Before["name"] = existingTag.Name
		}
		if in.GetNameI18N() != "" && in.GetNameI18N() != utils.JSON(existingTag.NameI18n) {
			snapshot.Before["nameI18N"] = existingTag.NameI18n
		}
		if in.GetMatchKeywords() != nil && !utils.EqualJSON(in.GetMatchKeywords(), existingTag.MatchKeywords) {
			snapshot.Before["matchKeywords"] = existingTag.MatchKeywords
		}
		if in.GetSortNo() > 0 && in.GetSortNo() != existingTag.SortNo {
			snapshot.Before["sortNo"] = existingTag.SortNo
		}
		if in.GetStatus() > 0 && in.GetStatus() != existingTag.Status {
			snapshot.Before["status"] = existingTag.Status
		}
	}

	defer audit.Change(l.ctx, l.svcCtx.LogCenterRpc, "game.tag.update", &err, func(error) audit.Operation {
		return snapshot.Operation("game-tag", err)
	})()

	if l.svcCtx == nil || l.svcCtx.DAOManager == nil {
		return &platform_game.UpdateGameTagResp{
			Code:    500,
			Message: "DAO Manager not available",
		}, nil
	}

	// 先处理 SortNo 的链式更新（如果有更新）
	if in.GetSortNo() > 0 && in.GetSortNo() != existingTag.SortNo {
		oldSortNo := existingTag.SortNo
		newSortNo := int64(in.GetSortNo())
		l.Infof("[RPC UpdateGameTag] triggering sort chain update: id=%s, oldSortNo=%d, newSortNo=%d", targetID, oldSortNo, newSortNo)

		l.updateSortNoChain(oldSortNo, newSortNo)
	}

	// 更新游戏标签
	tag, err := l.svcCtx.DAOManager.GameTag.UpdateGameTag(
		l.ctx,
		in.GetId(),
		in.GetName(),
		in.GetNameI18N(),
		in.GetMatchKeywords(),
		int64(in.GetSortNo()),
		int64(in.GetStatus()),
		in.GetGameCheckList(),
	)
	if err != nil {
		l.Errorf("[UpdateGameTag] update failed: %v", err)
		return &platform_game.UpdateGameTagResp{
			Code:    500,
			Message: err.Error(),
		}, nil
	}

	// 记录修改后的数据，字段要与Before一致
	snapshot.After = map[string]any{}
	if existingTag != nil {
		if in.GetName() != "" && in.GetName() != existingTag.Name {
			snapshot.After["name"] = tag.Name
		}
		if in.GetNameI18N() != "" && in.GetNameI18N() != utils.JSON(existingTag.NameI18n) {
			snapshot.After["nameI18N"] = tag.NameI18n
		}
		if in.GetMatchKeywords() != nil && !utils.EqualJSON(in.GetMatchKeywords(), existingTag.MatchKeywords) {
			snapshot.After["matchKeywords"] = tag.MatchKeywords
		}
		if in.GetSortNo() > 0 && in.GetSortNo() != existingTag.SortNo {
			snapshot.After["sortNo"] = tag.SortNo
		}
		if in.GetStatus() > 0 && in.GetStatus() != existingTag.Status {
			snapshot.After["status"] = tag.Status
		}
	}
	dataList := logic.GameTagModelToProtoList(l.svcCtx, l.ctx, []*ent.GameTag{tag})

	if len(dataList) == 0 {
		return &platform_game.UpdateGameTagResp{
			Code:    0,
			Message: "success",
			Data:    nil,
		}, nil
	}
	return &platform_game.UpdateGameTagResp{
		Code:    0,
		Message: "success",
		Data:    dataList[0],
	}, nil
}

// updateSortNoChain 处理 SortNo 变更时的链式更新
// 当游戏标签的 SortNo 从 oldSortNo 更新为 newSortNo 时，中间的标签需要向下移动
// 例如：oldSortNo=4, newSortNo=6，则 sortNo=5,6 的标签需要分别变为 4,5
func (l *UpdateGameTagLogic) updateSortNoChain(oldSortNo int64, newSortNo int64) {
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

	// 查询需要更新的标签（更新完会更新当前标签，不需要排除当前标签）
	tagsToUpdate, err := l.svcCtx.DAOManager.GameTag.GetGameTagBySortNoRange(ctx, minSortNo, maxSortNo)

	if err != nil {
		l.Errorf("[updateSortNoChain] query tags failed: %v", err)
		return
	}

	if len(tagsToUpdate) == 0 {
		l.Infof("[updateSortNoChain] no tags need to update")
		return
	}

	l.Infof("[updateSortNoChain] found %d tags to update", len(tagsToUpdate))

	// 准备更新任务
	type updateTask struct {
		id      int64
		oldSort int64
		newSort int64
	}

	var tasks []updateTask
	if newSortNo > oldSortNo {
		// 向下移动
		for _, t := range tagsToUpdate {
			tasks = append(tasks, updateTask{
				id:      t.ID,
				oldSort: t.SortNo,
				newSort: t.SortNo - 1,
			})
		}
	} else {
		// 向上移动
		for _, t := range tagsToUpdate {
			tasks = append(tasks, updateTask{
				id:      t.ID,
				oldSort: t.SortNo,
				newSort: t.SortNo + 1,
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
				l.svcCtx.DAOManager.GameTag.UpdateGameTagSortNo(ctx, task.id, task.newSort)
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
