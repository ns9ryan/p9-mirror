package gametagservicelogic

import (
	"context"
	"time"

	"github.com/zeromicro/go-zero/core/logx"
	"oa.98ent.com/p9/common/audit"
	"oa.98ent.com/p9/platform-game/rpc/internal/constant"
	"oa.98ent.com/p9/platform-game/rpc/internal/logic"
	"oa.98ent.com/p9/platform-game/rpc/internal/svc"
	"oa.98ent.com/p9/platform-game/rpc/pb/platform_game"
)

type PinTopGameTagLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewPinTopGameTagLogic(ctx context.Context, svcCtx *svc.ServiceContext) *PinTopGameTagLogic {
	return &PinTopGameTagLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// 游戏标签置顶
func (l *PinTopGameTagLogic) PinTopGameTag(in *platform_game.PinTopGameTagRequest) (_ *platform_game.PinTopGameTagResp, err error) {
	var snapshot *logic.GameOperationSnapshot
	defer func() {
		if snapshot != nil {
			audit.Change(l.ctx, l.svcCtx.LogCenterRpc, "game.tag.update", &err, func(error) audit.Operation {
				return snapshot.Operation("game-tag", err)
			})()
		}
	}()

	l.Infof("[RPC PinTopGameTag] received request: tag_id=%d", in.TagId)

	if l.svcCtx == nil || l.svcCtx.DAOManager == nil {
		return &platform_game.PinTopGameTagResp{
			Code:    constant.CodeInternalError,
			Message: "DAO Manager not available",
		}, nil
	}

	// 查询要置顶的标签
	tagRecord, err := l.svcCtx.DAOManager.GameTag.GetGameTagByIDNotDeleted(l.ctx, in.TagId)
	if err != nil {
		l.Errorf("[RPC PinTopGameTag] failed to get tag by id: %v", err)
		return &platform_game.PinTopGameTagResp{
			Code:    constant.CodeInternalError,
			Message: err.Error(),
		}, nil
	}

	// 创建 snapshot，使用 ID 作为 TargetID
	snapshot = &logic.GameOperationSnapshot{TargetID: tagRecord.Name}
	// 记录原始数据
	snapshot.Before = map[string]any{"sortNo": tagRecord.SortNo}

	// 获取sort_no最小的第一条记录
	minSortTag, err := l.svcCtx.DAOManager.GameTag.GetGameTagByMinSortNo(l.ctx)
	if err != nil {
		l.Errorf("[RPC PinTopGameTag] failed to get tag with min sort_no: %v", err)
		return &platform_game.PinTopGameTagResp{
			Code:    constant.CodeInternalError,
			Message: err.Error(),
		}, nil
	}
	var newSortNo int64
	// 如果最小soft_no <= 1，则所有标签重新排序
	if minSortTag.SortNo <= 1 {
		l.Infof("[RPC PinTopGameTag] min sort_no=%d <= 1, resetting all tags", minSortTag.SortNo)

		// 获取所有标签（按sort_no升序）
		allTags, err := l.svcCtx.DAOManager.GameTag.GetAllGameTagList(l.ctx)
		if err != nil {
			l.Errorf("[RPC PinTopGameTag] failed to get all tags: %v", err)
			return &platform_game.PinTopGameTagResp{
				Code:    constant.CodeInternalError,
				Message: err.Error(),
			}, nil
		}

		if len(allTags) == 0 {
			return &platform_game.PinTopGameTagResp{
				Code:    constant.CodeSuccess,
				Message: "No tags found",
			}, nil
		}

		// 重新排序
		for i, tag := range allTags {
			newSortNo := int64(10001 + i)
			_, err := l.svcCtx.DB.GameTag.UpdateOneID(tag.ID).SetSortNo(newSortNo).SetUpdatedAt(time.Now()).Save(l.ctx)
			if err != nil {
				l.Errorf("[RPC PinTopGameTag] failed to update sort_no for tag id=%d: %v", tag.ID, err)
				return &platform_game.PinTopGameTagResp{
					Code:    constant.CodeInternalError,
					Message: err.Error(),
				}, nil
			}
		}
		newSortNo = 10000
	} else {
		// 否则，把当前标签的sort_no设置为 (最小sort_no - 1)
		newSortNo = minSortTag.SortNo - 1
	}

	l.Infof("[RPC PinTopGameTag] setting tag_id=%d sort_no to %d", in.TagId, newSortNo)

	_, err = l.svcCtx.DB.GameTag.UpdateOneID(tagRecord.ID).SetSortNo(newSortNo).SetUpdatedAt(time.Now()).Save(l.ctx)
	if err != nil {
		l.Errorf("[RPC PinTopGameTag] failed to update tag: %v", err)
		return &platform_game.PinTopGameTagResp{
			Code:    constant.CodeInternalError,
			Message: err.Error(),
		}, nil
	}

	// 记录修改后的数据
	snapshot.After = map[string]any{"sortNo": newSortNo}

	return &platform_game.PinTopGameTagResp{
		Code:    constant.CodeSuccess,
		Message: "Tag " + tagRecord.Name + " pinned to top",
	}, nil
}
