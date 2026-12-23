package operatorgameallocationservicelogic

import (
	"context"

	"oa.98ent.com/p9/platform-game/rpc/internal/constant"
	"oa.98ent.com/p9/platform-game/rpc/internal/svc"
	"oa.98ent.com/p9/platform-game/rpc/pb/platform_game"

	"github.com/zeromicro/go-zero/core/logx"
)

type GetOperatorResourceAllocationListLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewGetOperatorResourceAllocationListLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetOperatorResourceAllocationListLogic {
	return &GetOperatorResourceAllocationListLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// 获取分站资源分配列表（通用，支持所有资源类型：game, category, channel, provider, homepage_layout）
func (l *GetOperatorResourceAllocationListLogic) GetOperatorResourceAllocationList(in *platform_game.GetOperatorResourceListRequest) (*platform_game.GetOperatorResourceListResp, error) {
	l.Infof("[RPC GetOperatorResourceAllocationList] received req: operator_code=%s, resource_type=%s, code=%s",
		in.GetOperatorCode(), in.GetResourceType(), in.GetCode())

	if l.svcCtx == nil || l.svcCtx.DAOManager == nil {
		l.Errorf("[RPC GetOperatorResourceAllocationList] DAO Manager not available")
		return &platform_game.GetOperatorResourceListResp{}, nil
	}

	if in.GetOperatorCode() == "" {
		l.Errorf("[RPC GetOperatorResourceAllocationList] operator_code is required")
		return &platform_game.GetOperatorResourceListResp{}, nil
	}

	if in.GetResourceType() == "" {
		l.Errorf("[RPC GetOperatorResourceAllocationList] resource_type is required")
		return &platform_game.GetOperatorResourceListResp{}, nil
	}

	// check_status=2 表示未分配，查询资源列表，并标记未分配的
	return l.getUnallocatedResources(in)
}

// getUnallocatedResources 查询未分配的资源
func (l *GetOperatorResourceAllocationListLogic) getUnallocatedResources(in *platform_game.GetOperatorResourceListRequest) (*platform_game.GetOperatorResourceListResp, error) {
	resourceType := in.GetResourceType()
	var recordList []*platform_game.OperatorResourceInfo
	var err error

	// 根据资源类型查询对应的资源表
	switch resourceType {
	case constant.ResourceTypeGame:
		records, queryErr := l.svcCtx.DAOManager.Game.GetAllGames(l.ctx)
		if queryErr != nil {
			l.Errorf("[RPC GetOperatorResourceAllocationList] query Game failed: %v", queryErr)
			return &platform_game.GetOperatorResourceListResp{}, nil
		}
		for _, r := range records {
			recordList = append(recordList, &platform_game.OperatorResourceInfo{
				Id:           r.ID,
				OperatorCode: in.GetOperatorCode(),
				Name:         r.Name,
				ResourceType: resourceType,
				Code:         r.GameCode,
				Status:       int32(r.Status),
				CreatedAt:    r.CreatedAt.Unix(),
				UpdatedAt:    r.UpdatedAt.Unix(),
			})
		}
		err = queryErr

	case constant.ResourceTypeCategory:
		records, queryErr := l.svcCtx.DAOManager.GameCategory.GetAllGameCategories(l.ctx)
		if queryErr != nil {
			l.Errorf("[RPC GetOperatorResourceAllocationList] query GameCategory failed: %v", queryErr)
			return &platform_game.GetOperatorResourceListResp{}, nil
		}
		for _, r := range records {
			recordList = append(recordList, &platform_game.OperatorResourceInfo{
				Id:           r.ID,
				OperatorCode: in.GetOperatorCode(),
				Name:         r.CategoryCode,
				ResourceType: resourceType,
				Code:         r.CategoryCode,
				Status:       int32(r.Status),
				CreatedAt:    r.CreatedAt.Unix(),
				UpdatedAt:    r.UpdatedAt.Unix(),
			})
		}
		err = queryErr

	case constant.ResourceTypeChannel:
		records, queryErr := l.svcCtx.DAOManager.GameChannel.GetAllGameChannels(l.ctx)
		if queryErr != nil {
			l.Errorf("[RPC GetOperatorResourceAllocationList] query GameChannel failed: %v", queryErr)
			return &platform_game.GetOperatorResourceListResp{}, nil
		}
		for _, r := range records {
			recordList = append(recordList, &platform_game.OperatorResourceInfo{
				Id:           r.ID,
				OperatorCode: in.GetOperatorCode(),
				Name:         r.ChannelCode,
				ResourceType: resourceType,
				Code:         r.ChannelCode,
				Status:       int32(r.Status),
				CreatedAt:    r.CreatedAt.Unix(),
				UpdatedAt:    r.UpdatedAt.Unix(),
			})
		}
		err = queryErr

	case constant.ResourceTypeProvider:
		records, queryErr := l.svcCtx.DAOManager.GameProvider.GetAllGameProviders(l.ctx)
		if queryErr != nil {
			l.Errorf("[RPC GetOperatorResourceAllocationList] query GameProvider failed: %v", queryErr)
			return &platform_game.GetOperatorResourceListResp{}, nil
		}
		for _, r := range records {
			recordList = append(recordList, &platform_game.OperatorResourceInfo{
				Id:           r.ID,
				OperatorCode: in.GetOperatorCode(),
				Name:         r.ProviderCode,
				ResourceType: resourceType,
				Code:         r.ProviderCode,
				Status:       int32(r.Status),
				CreatedAt:    r.CreatedAt.Unix(),
				UpdatedAt:    r.UpdatedAt.Unix(),
			})
		}
		err = queryErr

	case constant.ResourceTypeHomepageLayout:
		records, queryErr := l.svcCtx.DAOManager.GameHomepageLayout.GetAllGameHomepageLayouts(l.ctx)
		if queryErr != nil {
			l.Errorf("[RPC GetOperatorResourceAllocationList] query GameHomepageLayout failed: %v", queryErr)
			return &platform_game.GetOperatorResourceListResp{}, nil
		}
		for _, r := range records {
			recordList = append(recordList, &platform_game.OperatorResourceInfo{
				Id:           r.ID,
				OperatorCode: in.GetOperatorCode(),
				Name:         r.Code,
				ResourceType: resourceType,
				Code:         r.Code,
				Status:       int32(r.Status),
				CreatedAt:    r.CreatedAt.Unix(),
				UpdatedAt:    r.UpdatedAt.Unix(),
			})
		}
		err = queryErr

	default:
		l.Errorf("[RPC GetOperatorResourceAllocationList] unsupported resource_type: %s", resourceType)
		return &platform_game.GetOperatorResourceListResp{}, nil
	}

	if err != nil {
		return &platform_game.GetOperatorResourceListResp{}, nil
	}

	// 查询这些 codes 是否在 OperatorGameAllocation 中有分配
	allocationCodeList, err := l.svcCtx.DAOManager.OperatorGameAllocation.FindCodesByOperatorCodeAndType(
		l.ctx,
		in.GetOperatorCode(),
		resourceType,
	)
	if err != nil {
		l.Errorf("[RPC GetOperatorResourceAllocationList] query allocated codes failed: %v", err)
		return &platform_game.GetOperatorResourceListResp{}, nil
	}
	// 将 allocationCodeList 转换为 map 以便快速查找
	allocationCodeMap := make(map[string]bool, len(allocationCodeList))
	for _, code := range allocationCodeList {
		allocationCodeMap[code] = true
	}

	// 构建返回结果
	for _, r := range recordList {
		checkStatus := int32(2) // 未分配
		if allocationCodeMap[r.Code] {
			checkStatus = 1 // 已分配
		}
		r.CheckStatus = checkStatus
	}

	l.Infof("[RPC GetOperatorResourceAllocationList] unallocated success")
	return &platform_game.GetOperatorResourceListResp{
		Items: recordList,
	}, nil
}
