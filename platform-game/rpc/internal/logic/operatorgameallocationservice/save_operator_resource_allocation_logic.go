package operatorgameallocationservicelogic

import (
	"context"

	"oa.98ent.com/p9/common/audit"
	"oa.98ent.com/p9/platform-game/rpc/ent"
	"oa.98ent.com/p9/platform-game/rpc/internal/constant"
	"oa.98ent.com/p9/platform-game/rpc/internal/logic"
	"oa.98ent.com/p9/platform-game/rpc/internal/svc"
	"oa.98ent.com/p9/platform-game/rpc/pb/platform_game"

	"github.com/zeromicro/go-zero/core/logx"
)

type SaveOperatorResourceAllocationLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewSaveOperatorResourceAllocationLogic(ctx context.Context, svcCtx *svc.ServiceContext) *SaveOperatorResourceAllocationLogic {
	return &SaveOperatorResourceAllocationLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// 保存分站资源分配（通用，支持所有资源类型）
func (l *SaveOperatorResourceAllocationLogic) SaveOperatorResourceAllocation(in *platform_game.SaveOperatorResourceAllocationRequest) (_ *platform_game.SaveOperatorResourceAllocationResp, err error) {
	var resp platform_game.SaveOperatorResourceAllocationResp
	resp.Total = int64(len(in.GetItems()))

	snapshot := &logic.GameOperationSnapshot{TargetID: in.GetOperatorCode()}
	defer audit.Change(l.ctx, l.svcCtx.LogCenterRpc, "game.allocation.save", &err, func(error) audit.Operation {
		snapshot.After = map[string]any{
			"operator_code": in.GetOperatorCode(),
			"resource_type": in.GetResourceType(),
			"total":         resp.Total,
			"created":       resp.Created,
			"deleted":       resp.Deleted,
		}
		return snapshot.Operation("game-allocation", err)
	})()

	if l.svcCtx == nil || l.svcCtx.DAOManager == nil {
		l.Errorf("[SaveOperatorResourceAllocation] database not available")
		return &resp, nil
	}

	operatorCode := in.GetOperatorCode()
	resourceType := in.GetResourceType()

	if operatorCode == "" {
		l.Errorf("[SaveOperatorResourceAllocation] operator_code is empty")
		return &resp, nil
	}

	if resourceType == "" {
		l.Errorf("[SaveOperatorResourceAllocation] resource_type is empty")
		return &resp, nil
	}

	items := in.GetItems()

	for _, item := range items {
		if item == nil {
			resp.Failed++
			continue
		}

		code := item.GetCode()
		checkStatus := item.GetCheckStatus()

		// 查询 OperatorGameAllocation 是否存在分配记录
		existRecord, err := l.svcCtx.DAOManager.OperatorGameAllocation.GetByOperatorCodeAndTypeAndCode(
			l.ctx,
			operatorCode,
			resourceType,
			code,
		)
		if err != nil && !ent.IsNotFound(err) {
			l.Errorf("[SaveOperatorResourceAllocation] query failed: operator_code=%s, resource_type=%s, code=%s, err=%v",
				operatorCode, resourceType, code, err)
			resp.Failed++
			continue
		}

		// 记录存在
		if existRecord != nil {
			if checkStatus == 1 {
				// 分配状态不变
				resp.Exist++
			} else if checkStatus == 2 {
				// 删除分配记录
				err := l.svcCtx.DAOManager.OperatorGameAllocation.Delete(l.ctx, existRecord.ID)
				if err != nil {
					l.Errorf("[SaveOperatorResourceAllocation] delete failed: id=%d, err=%v",
						existRecord.ID, err)
					resp.Failed++
					continue
				}
				resp.Deleted++
			}
		} else {
			// 记录不存在
			if checkStatus == 1 {
				// 创建分配记录
				// 根据资源类型验证资源是否存在
				err := l.validateResource(resourceType, code)
				if err != nil {
					l.Errorf("[SaveOperatorResourceAllocation] validate resource failed: resource_type=%s, code=%s, err=%v",
						resourceType, code, err)
					resp.Failed++
					continue
				}

				// 创建分配记录
				_, err = l.svcCtx.DAOManager.OperatorGameAllocation.Create(
					l.ctx,
					operatorCode,
					resourceType,
					code,
					code, // name 默认为 code
					1,    // status=1 表示启用
				)
				if err != nil {
					l.Errorf("[SaveOperatorResourceAllocation] create failed: operator_code=%s, resource_type=%s, code=%s, err=%v",
						operatorCode, resourceType, code, err)
					resp.Failed++
					continue
				}
				resp.Created++

				// 如果资源类型为游戏，需要添加其分类、供应商、渠道到分配表
				if resourceType == constant.ResourceTypeGame {
					l.addGameRelatedResources(operatorCode, code)
				}
			}
			// checkStatus == 2 时，记录不存在，不需要删除，直接 skip
		}
	}

	return &resp, nil
}

// validateResource 根据资源类型验证资源是否存在
func (l *SaveOperatorResourceAllocationLogic) validateResource(resourceType string, code string) error {
	switch resourceType {
	case constant.ResourceTypeGame:
		record, err := l.svcCtx.DAOManager.Game.GetGameByCode(l.ctx, code)
		if err != nil || record == nil {
			return err
		}
	case constant.ResourceTypeCategory:
		record, err := l.svcCtx.DAOManager.GameCategory.GetGameCategoryByCode(l.ctx, code)
		if err != nil || record == nil {
			return err
		}
	case constant.ResourceTypeChannel:
		record, err := l.svcCtx.DAOManager.GameChannel.GetGameChannelByCode(l.ctx, code)
		if err != nil || record == nil {
			return err
		}
	case constant.ResourceTypeProvider:
		record, err := l.svcCtx.DAOManager.GameProvider.GetGameProviderByCode(l.ctx, code)
		if err != nil || record == nil {
			return err
		}
	case constant.ResourceTypeHomepageLayout:
		record, err := l.svcCtx.DAOManager.GameHomepageLayout.GetGameHomepageLayoutByCode(l.ctx, code)
		if err != nil || record == nil {
			return err
		}
	}
	return nil
}

// addGameRelatedResources 添加游戏相关的分类、供应商、渠道到分配表
func (l *SaveOperatorResourceAllocationLogic) addGameRelatedResources(operatorCode string, gameCode string) {
	// 获取游戏的扩展信息
	gameRecord, err := l.svcCtx.DAOManager.Game.GetGameByCode(l.ctx, gameCode)
	if err != nil || gameRecord == nil {
		l.Errorf("[addGameRelatedResources] game not found: game_code=%s, err=%v", gameCode, err)
		return
	}

	// 添加游戏分类到分配表（如果分类存在）
	if gameRecord.CategoryCode != "" {
		categoryAlloc, err := l.svcCtx.DAOManager.OperatorGameAllocation.GetByOperatorCodeAndTypeAndCode(
			l.ctx, operatorCode, constant.ResourceTypeCategory, gameRecord.CategoryCode)
		if err != nil && !ent.IsNotFound(err) {
			l.Errorf("[addGameRelatedResources] query category failed: operator_code=%s, category_code=%s, err=%v",
				operatorCode, gameRecord.CategoryCode, err)
		} else if categoryAlloc == nil {
			_, err = l.svcCtx.DAOManager.OperatorGameAllocation.Create(
				l.ctx, operatorCode, constant.ResourceTypeCategory, gameRecord.CategoryCode, gameRecord.CategoryCode, 1)
			if err != nil {
				l.Errorf("[addGameRelatedResources] create category failed: operator_code=%s, category_code=%s, err=%v",
					operatorCode, gameRecord.CategoryCode, err)
			} else {
				l.Infof("[addGameRelatedResources] category allocated: operator_code=%s, category_code=%s",
					operatorCode, gameRecord.CategoryCode)
			}
		} else {
			l.Infof("[addGameRelatedResources] category already allocated: operator_code=%s, category_code=%s",
				operatorCode, gameRecord.CategoryCode)
		}
	}

	// 添加游戏供应商到分配表（如果供应商存在）
	if gameRecord.ProviderCode != "" {
		providerAlloc, err := l.svcCtx.DAOManager.OperatorGameAllocation.GetByOperatorCodeAndTypeAndCode(
			l.ctx, operatorCode, constant.ResourceTypeProvider, gameRecord.ProviderCode)
		if err != nil && !ent.IsNotFound(err) {
			l.Errorf("[addGameRelatedResources] query provider failed: operator_code=%s, provider_code=%s, err=%v",
				operatorCode, gameRecord.ProviderCode, err)
		} else if providerAlloc == nil {
			_, err = l.svcCtx.DAOManager.OperatorGameAllocation.Create(
				l.ctx, operatorCode, constant.ResourceTypeProvider, gameRecord.ProviderCode, gameRecord.ProviderCode, 1)
			if err != nil {
				l.Errorf("[addGameRelatedResources] create provider failed: operator_code=%s, provider_code=%s, err=%v",
					operatorCode, gameRecord.ProviderCode, err)
			} else {
				l.Infof("[addGameRelatedResources] provider allocated: operator_code=%s, provider_code=%s",
					operatorCode, gameRecord.ProviderCode)
			}
		} else {
			l.Infof("[addGameRelatedResources] provider already allocated: operator_code=%s, provider_code=%s",
				operatorCode, gameRecord.ProviderCode)
		}
	}

	// 添加游戏渠道到分配表（如果渠道存在）
	if gameRecord.ChannelCode != "" {
		channelAlloc, err := l.svcCtx.DAOManager.OperatorGameAllocation.GetByOperatorCodeAndTypeAndCode(
			l.ctx, operatorCode, constant.ResourceTypeChannel, gameRecord.ChannelCode)
		if err != nil && !ent.IsNotFound(err) {
			l.Errorf("[addGameRelatedResources] query channel failed: operator_code=%s, channel_code=%s, err=%v",
				operatorCode, gameRecord.ChannelCode, err)
		} else if channelAlloc == nil {
			_, err = l.svcCtx.DAOManager.OperatorGameAllocation.Create(
				l.ctx, operatorCode, constant.ResourceTypeChannel, gameRecord.ChannelCode, gameRecord.ChannelCode, 1)
			if err != nil {
				l.Errorf("[addGameRelatedResources] create channel failed: operator_code=%s, channel_code=%s, err=%v",
					operatorCode, gameRecord.ChannelCode, err)
			} else {
				l.Infof("[addGameRelatedResources] channel allocated: operator_code=%s, channel_code=%s",
					operatorCode, gameRecord.ChannelCode)
			}
		} else {
			l.Infof("[addGameRelatedResources] channel already allocated: operator_code=%s, channel_code=%s",
				operatorCode, gameRecord.ChannelCode)
		}
	}
}
