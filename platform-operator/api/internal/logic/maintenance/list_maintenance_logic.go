package maintenance

import (
	"context"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/zeromicro/go-zero/core/logx"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"oa.98ent.com/p9/platform-operator/api/internal/svc"
	"oa.98ent.com/p9/platform-operator/api/internal/types"
	message "oa.98ent.com/p9/platform-operator/rpc/pb/platformoperatorrpc/maintenancepb"
	"oa.98ent.com/p9/platform-operator/rpc/pb/platformoperatorrpc/operatorpb"
)

type ListMaintenanceLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

// NewListMaintenanceLogic 构造分站维护列表，不读取或更改计划。
func NewListMaintenanceLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ListMaintenanceLogic {
	return &ListMaintenanceLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

// ListMaintenance 先查分站资料，再补本服务维护快照；缺计划只在响应补默认值。
func (l *ListMaintenanceLogic) ListMaintenance(req *types.ListMaintenanceRequest) (*types.ListMaintenanceResponse, error) {
	ctx, cancel := context.WithTimeout(l.ctx, 20*time.Second) // 限制搜索、认证和计划查询总预算。
	defer cancel()
	ctx, err := maintenanceContext(ctx, l.svcCtx, "/operator-maintenance/list") // 复用Core认证，只允许有列表权限的总站管理员查询。
	if err != nil {
		return nil, err
	}
	if l.svcCtx.MaintenanceRpc == nil || l.svcCtx.OperatorRpc == nil {
		return nil, status.Error(codes.Unavailable, "维护或分站资料RPC未配置")
	}
	request := *req // 只修改副本，不更改HTTP请求对象。
	request.Page = max(request.Page, 1)
	if request.PageSize <= 0 {
		request.PageSize = 20
	}
	request.PageSize = min(request.PageSize, 100)
	if request.Page > math.MaxInt32/request.PageSize {
		return nil, status.Error(codes.InvalidArgument, "页码超出范围")
	}
	sites, total, err := l.maintenanceSites(ctx, &request) // API直接调用分站资料，不在本站RPC查询他人服务。
	if err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(sites))
	for _, site := range sites {
		ids = append(ids, site.GetId())
	}
	// 只为当前页分站查询本站RPC的计划及投递状态，不触发下发。
	states, err := l.svcCtx.MaintenanceRpc.Lookup(ctx, &message.MaintenanceLookupRequest{OperatorIds: ids})
	if err != nil {
		return nil, err
	}
	// 按分站ID合并资料和维护计划，不依赖两个RPC的返回顺序。
	byID := make(map[int64]*message.MaintenanceState, len(states.GetList()))
	for _, state := range states.GetList() {
		byID[state.OperatorId] = state
	}
	result := &types.ListMaintenanceResponse{
		List:  make([]types.MaintenanceSite, 0, len(sites)), // 当前页分站，无数据时返回空数组。
		Total: total,                                        // 资料查询筛选后的分站总数。
	}
	for _, site := range sites {
		state := byID[site.GetId()]
		delivery := int64(-1) // 没有计划不是待下发。
		if state != nil {
			delivery = state.GetDeliveryStatus()
		}
		result.List = append(result.List, types.MaintenanceSite{
			Id:                   site.GetId(),                             // 分站资料ID。
			Name:                 site.GetName(),                           // 资料服务返回的分站名称。
			Code:                 site.GetCode(),                           // 资料服务返回的分站编码。
			Revision:             state.GetRevision(),                      // 总站当前计划版本。
			StartsAt:             state.GetStartsAt(),                      // 开始Unix毫秒，无计划为0。
			EndsAt:               state.GetEndsAt(),                        // 结束Unix毫秒，无计划为0。
			NotifyBefore:         state.GetNotifyBefore(),                  // 是否开启提前提醒。
			AutoOpen:             state.GetAutoOpen(),                      // 有效计划的结束方式。
			HasPlan:              state.GetHasPlan(),                       // 当前总站计划标记。
			Messages:             maintenanceMessages(state.GetMessages()), // 当前文案，未填写返回空数组。
			ScheduledMaintenance: state.GetScheduledMaintenance(),          // 按总站时钟推算的计划状态。
			DeliveryStatus:       delivery,                                 // 最新指令的下发状态，不代表已到点执行。
			OnlineCount:          0,                                        // 暂未接真实人数，前端不能将0当作无人在线。
			OnlineCountKnown:     false,                                    // false表示在线人数未知。
		})
	}
	return result, nil
}

// maintenanceSites 现有资料RPC仅支持名称或编码综合搜索；关键词时有界收集再按指定字段筛选，保证分页总数。
func (l *ListMaintenanceLogic) maintenanceSites(ctx context.Context, req *types.ListMaintenanceRequest) ([]*operatorpb.OperatorInfo, int64, error) {
	keyword := strings.TrimSpace(req.Keyword) // 去掉搜索词两端空格，名称或编码匹配均不区分大小写。
	if !utf8.ValidString(keyword) || utf8.RuneCountInString(keyword) > 100 {
		return nil, 0, status.Error(codes.InvalidArgument, "关键字最多100字")
	}
	if req.SearchField != "" && req.SearchField != "name" && req.SearchField != "code" {
		return nil, 0, status.Error(codes.InvalidArgument, "搜索字段须为name或code")
	}
	// 无关键字直接复用资料服务分页，有关键字再按指定字段筛选。
	if keyword == "" {
		result, err := l.svcCtx.OperatorRpc.List(ctx, &operatorpb.ListOperatorsRequest{
			Page:     req.Page,
			PageSize: req.PageSize,
		})
		return result.GetList(), result.GetTotal(), err
	}
	// 资料服务只支持综合搜索，先有界收集候选，再按名称或编码过滤。
	result := make([]*operatorpb.OperatorInfo, 0)
	for page := int64(1); page <= 100; page++ { // 最多核实10000个候选，超出明确报错，不返回错误总数。
		batch, err := l.svcCtx.OperatorRpc.List(ctx, &operatorpb.ListOperatorsRequest{
			Page:     page,
			PageSize: 100,
			Keyword:  &keyword,
		})
		if err != nil {
			return nil, 0, err
		}
		if batch.GetTotal() > 10000 {
			return nil, 0, status.Error(codes.ResourceExhausted, "匹配分站过多，请缩小搜索范围")
		}
		for _, site := range batch.GetList() {
			text := site.GetName()
			if req.SearchField == "code" {
				text = site.GetCode()
			}
			if strings.Contains(strings.ToLower(text), strings.ToLower(keyword)) {
				result = append(result, site)
			}
		}
		if page*100 >= batch.GetTotal() {
			break
		}
		if len(batch.GetList()) == 0 {
			return nil, 0, status.Error(codes.Aborted, "分站资料发生变化，请重试")
		}
	}
	// 过滤完再计算总数和当前页，避免用候选总数冒充匹配总数。
	total := int64(len(result))
	start := min((req.Page-1)*req.PageSize, total)
	end := min(start+req.PageSize, total)
	return result[start:end], total, nil
}
