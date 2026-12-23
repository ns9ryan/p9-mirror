package operatorgameallocationservicelogic

import (
	"context"
	"sort"
	"sync"

	"oa.98ent.com/p9/common/modules/cache"
	"oa.98ent.com/p9/platform-game/rpc/internal/constant"
	"oa.98ent.com/p9/platform-game/rpc/internal/svc"
	"oa.98ent.com/p9/platform-game/rpc/internal/utils"
	"oa.98ent.com/p9/platform-game/rpc/pb/platform_game"

	"github.com/zeromicro/go-zero/core/logx"
)

type GetOperatorGameAllocationListLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewGetOperatorGameAllocationListLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetOperatorGameAllocationListLogic {
	return &GetOperatorGameAllocationListLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// 获取分站游戏分配列表
// operators: 由 API 层传入的分站列表
func (l *GetOperatorGameAllocationListLogic) GetOperatorGameAllocationList(in *platform_game.GetOperatorGameAllocationListRequest) (*platform_game.GetOperatorGameAllocationListResp, error) {
	l.Infof("[RPC GetOperatorGameAllocationList] received req: operator_code=%s, page=%d, page_size=%d, operators_count=%d", in.OperatorCode, in.Page, in.PageSize, len(in.Operators))
	if l.svcCtx == nil || l.svcCtx.DAOManager == nil {
		l.Errorf("[RPC GetOperatorGameAllocationList] DAO Manager not available")
		return &platform_game.GetOperatorGameAllocationListResp{
			Code:    constant.CodeInternalError,
			Message: "DAO Manager not available",
		}, nil
	}

	page, pageSize := utils.HandlePage(int64(in.Page), int64(in.PageSize))

	// 使用入参传入的分站列表
	operators := in.Operators
	if operators == nil || len(operators) == 0 {
		l.Infof("[RPC GetOperatorGameAllocationList] empty operators list")
		return &platform_game.GetOperatorGameAllocationListResp{
			Code:     constant.CodeSuccess,
			Message:  "success",
			Items:    make([]*platform_game.OperatorGameAllocationInfo, 0),
			Total:    0,
			Page:     int32(page),
			PageSize: int32(pageSize),
		}, nil
	}

	total := int64(len(operators))

	// 计算分页范围
	offset := (page - 1) * pageSize
	endOffset := offset + pageSize
	if endOffset > total {
		endOffset = total
	}
	if offset > total {
		offset = total
	}

	// 并发查询每个分站的相关数据
	items := make([]*platform_game.OperatorGameAllocationInfo, 0, endOffset-offset)
	var wg sync.WaitGroup
	var mu sync.Mutex

	for _, operator := range operators {
		wg.Add(1)
		go func(operator *platform_game.OperatorInfo) {
			defer wg.Done()
			// operator := filteredOperators[idx]
			cacheKey := "operator_game_allocation:" + operator.Code

			// 先查询缓存
			if cachedData, found := cache.OneSecondsCache.GetCache(cacheKey); found {
				if info, ok := cachedData.(*platform_game.OperatorGameAllocationInfo); ok {
					mu.Lock()
					items = append(items, info)
					mu.Unlock()
					return
				}
			}

			// 获取四种关联数据的数量
			gameCount, _ := l.svcCtx.DAOManager.OperatorGameAllocation.CountByOperatorCodeAndType(l.ctx, operator.Code, constant.ResourceTypeGame)
			categoryCount, _ := l.svcCtx.DAOManager.OperatorGameAllocation.CountByOperatorCodeAndType(l.ctx, operator.Code, constant.ResourceTypeCategory)
			channelCount, _ := l.svcCtx.DAOManager.OperatorGameAllocation.CountByOperatorCodeAndType(l.ctx, operator.Code, constant.ResourceTypeChannel)
			providerCount, _ := l.svcCtx.DAOManager.OperatorGameAllocation.CountByOperatorCodeAndType(l.ctx, operator.Code, constant.ResourceTypeProvider)

			info := &platform_game.OperatorGameAllocationInfo{
				Id:                operator.Id,
				OperatorCode:      operator.Code,
				OpName:            operator.Name,
				GameCount:         int32(gameCount),
				GameCategoryCount: int32(categoryCount),
				GameChannelCount:  int32(channelCount),
				GameProviderCount: int32(providerCount),
				UpdatedAt:         operator.UpdatedAt,
			}

			// 缓存2s
			cache.OneSecondsCache.SetCache(cacheKey, info)

			mu.Lock()
			items = append(items, info)
			mu.Unlock()
		}(operator)
	}

	wg.Wait()
	// 按照ID排序
	sort.Slice(items, func(i, j int) bool {
		return items[i].Id > items[j].Id
	})

	l.Infof("[RPC GetOperatorGameAllocationList] success: total=%d, returned=%d", total, len(items))
	return &platform_game.GetOperatorGameAllocationListResp{
		Code:     constant.CodeSuccess,
		Message:  "success",
		Items:    items,
		Total:    total,
		Page:     int32(page),
		PageSize: int32(pageSize),
	}, nil
}
