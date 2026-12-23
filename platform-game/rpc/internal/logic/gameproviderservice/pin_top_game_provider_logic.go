package gameproviderservicelogic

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

type PinTopGameProviderLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewPinTopGameProviderLogic(ctx context.Context, svcCtx *svc.ServiceContext) *PinTopGameProviderLogic {
	return &PinTopGameProviderLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// 游戏供应商置顶
func (l *PinTopGameProviderLogic) PinTopGameProvider(in *platform_game.PinTopGameProviderRequest) (_ *platform_game.PinTopGameProviderResp, err error) {
	var snapshot *logic.GameOperationSnapshot
	defer func() {
		if snapshot != nil {
			audit.Change(l.ctx, l.svcCtx.LogCenterRpc, "game.provider.update", &err, func(error) audit.Operation {
				return snapshot.Operation("game-provider", err)
			})()
		}
	}()

	l.Infof("[RPC PinTopGameProvider] received request: provider_code=%s", in.ProviderCode)

	if l.svcCtx == nil || l.svcCtx.DAOManager == nil {
		return &platform_game.PinTopGameProviderResp{
			Code:    constant.CodeInternalError,
			Message: "DAO Manager not available",
		}, nil
	}

	// 查询要置顶的供应商
	providerRecord, err := l.svcCtx.DAOManager.GameProvider.GetGameProviderByCode(l.ctx, in.ProviderCode)
	if err != nil {
		l.Errorf("[RPC PinTopGameProvider] failed to get provider by code: %v", err)
		return &platform_game.PinTopGameProviderResp{
			Code:    constant.CodeInternalError,
			Message: err.Error(),
		}, nil
	}

	// 创建 snapshot，使用 ProviderCode 作为 TargetID
	snapshot = &logic.GameOperationSnapshot{TargetID: providerRecord.ProviderCode}
	// 记录原始数据
	snapshot.Before = map[string]any{"sortNo": providerRecord.SortNo}

	// 获取sort_no最小的第一条记录
	minSortProvider, err := l.svcCtx.DAOManager.GameProvider.GetGameProviderByMinSortNo(l.ctx)
	if err != nil {
		l.Errorf("[RPC PinTopGameProvider] failed to get provider with min sort_no: %v", err)
		return &platform_game.PinTopGameProviderResp{
			Code:    constant.CodeInternalError,
			Message: err.Error(),
		}, nil
	}
	var newSortNo int64
	// 如果最小sort_no <= 1，则所有供应商重新排序
	if minSortProvider.SortNo <= 1 {
		l.Infof("[RPC PinTopGameProvider] min sort_no=%d <= 1, resetting all providers", minSortProvider.SortNo)

		// 获取所有供应商（按sort_no升序）
		allProviders, err := l.svcCtx.DAOManager.GameProvider.GetAllGameProviders(l.ctx)
		if err != nil {
			l.Errorf("[RPC PinTopGameProvider] failed to get all providers: %v", err)
			return &platform_game.PinTopGameProviderResp{
				Code:    constant.CodeInternalError,
				Message: err.Error(),
			}, nil
		}

		if len(allProviders) == 0 {
			return &platform_game.PinTopGameProviderResp{
				Code:    constant.CodeSuccess,
				Message: "No providers found",
			}, nil
		}

		// 重新排序
		for i, provider := range allProviders {
			newSortNo := int64(10001 + i)
			_, err := l.svcCtx.DB.GameProvider.UpdateOneID(provider.ID).SetSortNo(newSortNo).SetUpdatedAt(time.Now()).Save(l.ctx)
			if err != nil {
				l.Errorf("[RPC PinTopGameProvider] failed to update sort_no for provider id=%d: %v", provider.ID, err)
				return &platform_game.PinTopGameProviderResp{
					Code:    constant.CodeInternalError,
					Message: err.Error(),
				}, nil
			}
		}
		newSortNo = 10000
	} else {
		// 否则，把当前供应商的sort_no设置为 (最小sort_no - 1)
		newSortNo = minSortProvider.SortNo - 1
	}

	l.Infof("[RPC PinTopGameProvider] setting provider_code=%s sort_no to %d", in.ProviderCode, newSortNo)

	_, err = l.svcCtx.DB.GameProvider.UpdateOneID(providerRecord.ID).SetSortNo(newSortNo).SetUpdatedAt(time.Now()).Save(l.ctx)
	if err != nil {
		l.Errorf("[RPC PinTopGameProvider] failed to update provider: %v", err)
		return &platform_game.PinTopGameProviderResp{
			Code:    constant.CodeInternalError,
			Message: err.Error(),
		}, nil
	}

	// 记录修改后的数据
	snapshot.After = map[string]any{"sortNo": newSortNo}

	return &platform_game.PinTopGameProviderResp{
		Code:    constant.CodeSuccess,
		Message: "Provider " + providerRecord.ProviderCode + " pinned to top",
	}, nil
}
