package activityservicelogic

import (
	"context"
	"fmt"

	"oa.98ent.com/p9/operator-report/rpc/internal/svc"
	"oa.98ent.com/p9/operator-report/rpc/pb/operator_report"

	"github.com/zeromicro/go-zero/core/logx"
)

type GetActivityStatsLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewGetActivityStatsLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetActivityStatsLogic {
	return &GetActivityStatsLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// maxActivityIDsPerBatch 单批活动 ID 上限（proto 约定 200）
const maxActivityIDsPerBatch = 200

// 批量查询活动统计数据（从 Doris 聚合）
func (l *GetActivityStatsLogic) GetActivityStats(in *operator_report.GetActivityStatsRequest) (*operator_report.GetActivityStatsResponse, error) {
	if in.OperatorCode == "" {
		return nil, fmt.Errorf("operator_code is required")
	}
	if len(in.ActivityIds) == 0 {
		return nil, fmt.Errorf("activity_ids is required")
	}
	if len(in.ActivityIds) > maxActivityIDsPerBatch {
		return nil, fmt.Errorf("activity_ids exceeds max batch size %d", maxActivityIDsPerBatch)
	}

	l.Infof("[GetActivityStats] operator_code: %s, activity_ids: %v", in.OperatorCode, in.ActivityIds)

	rows, err := l.svcCtx.DAOManager.ActivityStats.GetActivityStats(l.ctx, in.OperatorCode, in.ActivityIds)
	if err != nil {
		l.Errorf("[GetActivityStats] dao query failed: %v", err)
		return nil, err
	}

	resp := &operator_report.GetActivityStatsResponse{List: make([]*operator_report.ActivityStatItem, 0, len(rows))}
	for _, row := range rows {
		resp.List = append(resp.List, &operator_report.ActivityStatItem{
			ActivityId:         row.ActivityID,
			UnclaimedAmount:    row.UnclaimedAmount,
			PendingAuditAmount: row.PendingAuditAmount,
			RejectedAmount:    row.RejectedAmount,
			ClaimedAmount:      row.ClaimedAmount,
			ClaimedOrderCount:  row.ClaimedOrderCount,
			ClaimMemberCount:   row.ClaimMemberCount,
			ExpiredAmount:      row.ExpiredAmount,
			RiskBlockedAmount:  row.RiskBlockedAmount,
		})
	}
	return resp, nil
}
