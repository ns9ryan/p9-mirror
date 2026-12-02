// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package manage

import (
	"context"

	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/common/i18n"
	"oa.98ent.com/p9/operator-activity/pb/operatoractivityrpc/activitypb"
	"oa.98ent.com/p9/operator-admin-api/internal/svc"
	"oa.98ent.com/p9/operator-admin-api/internal/types"
	reportpb "oa.98ent.com/p9/operator-report/rpc/pb/operator_report"

	"github.com/zeromicro/go-zero/core/logx"
)

type ListActivityStatsLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

// 活动统计列表
func NewListActivityStatsLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ListActivityStatsLogic {
	return &ListActivityStatsLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *ListActivityStatsLogic) ListActivityStats(req *types.ListActivityStatsReq) (resp *types.ListActivityStatsResp, err error) {
	// Step 1：调 ActivityRpc 获取活动列表和分页（base info）
	rpcReq := &activitypb.ListActivityStatsReq{
		Page:     req.Page,
		PageSize: req.PageSize,
		Name:     req.Name,
		Lang:     i18n.Lang(l.ctx, nil),
		Id:       req.Id,
		Type:     req.Type,
		Status:   req.Status,
	}
	rpcResp, err := l.svcCtx.ActivityRpc.ListActivityStats(l.ctx, rpcReq)
	if err != nil {
		return nil, err
	}

	// 无数据时跳过 Doris 查询
	if len(rpcResp.GetList()) == 0 {
		return &types.ListActivityStatsResp{Total: rpcResp.GetTotal(), List: nil}, nil
	}

	// Step 2：提取 activity_ids，批量拉取 Doris 统计
	statsMap, err := l.fetchDorisStats(rpcResp.GetList())
	if err != nil {
		return nil, err
	}

	// Step 3：以 activity_id 为 key 合并，Doris 统计字段覆盖 PG 字段
	list := make([]types.ActivityStatsListItem, 0, len(rpcResp.GetList()))
	for _, item := range rpcResp.GetList() {
		listItem := toActivityStatsListItem(item)
		if s, ok := statsMap[item.GetId()]; ok {
			listItem.UnclaimedAmount = s.GetUnclaimedAmount()
			listItem.PendingAuditAmount = s.GetPendingAuditAmount()
			listItem.RejectedAmount = s.GetRejectedAmount()
			listItem.ClaimedAmount = s.GetClaimedAmount()
			listItem.ClaimMemberCount = s.GetClaimMemberCount()
			listItem.ExpiredAmount = s.GetExpiredAmount()
			listItem.RiskBlockedAmount = s.GetRiskBlockedAmount()
		}
		list = append(list, listItem)
	}

	return &types.ListActivityStatsResp{
		Total: rpcResp.GetTotal(),
		List:  list,
	}, nil
}

// fetchDorisStats 从 operator-report 批量拉取 Doris 活动统计，以 activity_id 为 key 返回 map。
func (l *ListActivityStatsLogic) fetchDorisStats(items []*activitypb.ActivityStatsListItem) (map[int64]*reportpb.ActivityStatItem, error) {
	activityIDs := make([]int64, 0, len(items))
	for _, item := range items {
		activityIDs = append(activityIDs, item.GetId())
	}

	claims := ctxdata.ClaimsFromCtx(l.ctx)
	statsResp, err := l.svcCtx.ReportActivityRpc.GetActivityStats(l.ctx,
		&reportpb.GetActivityStatsRequest{
			OperatorCode: claims.OperatorCode,
			ActivityIds:  activityIDs,
		})
	if err != nil {
		return nil, err
	}

	statsMap := make(map[int64]*reportpb.ActivityStatItem, len(statsResp.GetList()))
	for _, s := range statsResp.GetList() {
		statsMap[s.GetActivityId()] = s
	}
	return statsMap, nil
}
