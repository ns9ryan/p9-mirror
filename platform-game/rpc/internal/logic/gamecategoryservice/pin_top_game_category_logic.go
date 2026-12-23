package gamecategoryservicelogic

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

type PinTopGameCategoryLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewPinTopGameCategoryLogic(ctx context.Context, svcCtx *svc.ServiceContext) *PinTopGameCategoryLogic {
	return &PinTopGameCategoryLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// 游戏分类置顶
func (l *PinTopGameCategoryLogic) PinTopGameCategory(in *platform_game.PinTopGameCategoryRequest) (_ *platform_game.PinTopGameCategoryResp, err error) {
	var snapshot *logic.GameOperationSnapshot
	defer func() {
		if snapshot != nil {
			audit.Change(l.ctx, l.svcCtx.LogCenterRpc, "game.category.update", &err, func(error) audit.Operation {
				return snapshot.Operation("game-category", err)
			})()
		}
	}()

	l.Infof("[RPC PinTopGameCategory] received request: category_code=%s", in.CategoryCode)

	if l.svcCtx == nil || l.svcCtx.DAOManager == nil {
		return &platform_game.PinTopGameCategoryResp{
			Code:    constant.CodeInternalError,
			Message: "DAO Manager not available",
		}, nil
	}

	// 查询要置顶的分类
	categoryRecord, err := l.svcCtx.DAOManager.GameCategory.GetGameCategoryByCode(l.ctx, in.CategoryCode)
	if err != nil {
		l.Errorf("[RPC PinTopGameCategory] failed to get category by code: %v", err)
		return &platform_game.PinTopGameCategoryResp{
			Code:    constant.CodeInternalError,
			Message: err.Error(),
		}, nil
	}

	// 创建 snapshot，使用 CategoryCode 作为 TargetID
	snapshot = &logic.GameOperationSnapshot{TargetID: categoryRecord.CategoryCode}
	// 记录原始数据
	snapshot.Before = map[string]any{"sortNo": categoryRecord.SortNo}

	// 获取sort_no最小的第一条记录
	minSortCategory, err := l.svcCtx.DAOManager.GameCategory.GetGameCategoryByMinSortNo(l.ctx)
	if err != nil {
		l.Errorf("[RPC PinTopGameCategory] failed to get category with min sort_no: %v", err)
		return &platform_game.PinTopGameCategoryResp{
			Code:    constant.CodeInternalError,
			Message: err.Error(),
		}, nil
	}
	var newSortNo int64
	// 如果最小soft_no <= 1，则所有分类重新排序
	if minSortCategory.SortNo <= 1 {
		l.Infof("[RPC PinTopGameCategory] min sort_no=%d <= 1, resetting all categories", minSortCategory.SortNo)

		// 获取所有分类（按sort_no升序）
		allCategories, err := l.svcCtx.DAOManager.GameCategory.GetAllGameCategories(l.ctx)
		if err != nil {
			l.Errorf("[RPC PinTopGameCategory] failed to get all categories: %v", err)
			return &platform_game.PinTopGameCategoryResp{
				Code:    constant.CodeInternalError,
				Message: err.Error(),
			}, nil
		}

		if len(allCategories) == 0 {
			return &platform_game.PinTopGameCategoryResp{
				Code:    constant.CodeSuccess,
				Message: "No categories found",
			}, nil
		}

		// 重新排序
		for i, category := range allCategories {
			newSortNo := int64(10001 + i)
			_, err := l.svcCtx.DB.GameCategory.UpdateOneID(category.ID).SetSortNo(newSortNo).SetUpdatedAt(time.Now()).Save(l.ctx)
			if err != nil {
				l.Errorf("[RPC PinTopGameCategory] failed to update sort_no for category id=%d: %v", category.ID, err)
				return &platform_game.PinTopGameCategoryResp{
					Code:    constant.CodeInternalError,
					Message: err.Error(),
				}, nil
			}
		}
		newSortNo = 10000
	} else {
		// 否则，把当前分类的sort_no设置为 (最小sort_no - 1)
		newSortNo = minSortCategory.SortNo - 1
	}

	l.Infof("[RPC PinTopGameCategory] setting category_code=%s sort_no to %d", in.CategoryCode, newSortNo)

	_, err = l.svcCtx.DB.GameCategory.UpdateOneID(categoryRecord.ID).SetSortNo(newSortNo).SetUpdatedAt(time.Now()).Save(l.ctx)
	if err != nil {
		l.Errorf("[RPC PinTopGameCategory] failed to update category: %v", err)
		return &platform_game.PinTopGameCategoryResp{
			Code:    constant.CodeInternalError,
			Message: err.Error(),
		}, nil
	}

	// 记录修改后的数据
	snapshot.After = map[string]any{"sortNo": newSortNo}

	return &platform_game.PinTopGameCategoryResp{
		Code:    constant.CodeSuccess,
		Message: "Category " + categoryRecord.CategoryCode + " pinned to top",
	}, nil
}
