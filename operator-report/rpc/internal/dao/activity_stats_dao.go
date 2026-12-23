package dao

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/zeromicro/go-zero/core/logx"
	"oa.98ent.com/p9/operator-report/rpc/ent"
)

// ActivityStatsDao 活动统计数据访问对象（查询 Doris activity_order_stats_delta）
type ActivityStatsDao struct {
	db    *ent.Client
	sqlDB *sql.DB
}

// ActivityStatRow 活动统计聚合行
type ActivityStatRow struct {
	ActivityID         int64
	UnclaimedAmount    int64
	PendingAuditAmount int64
	RejectedAmount     int64
	ClaimedAmount      int64
	ClaimedOrderCount  int64
	ClaimMemberCount   int64
	ExpiredAmount      int64
	RiskBlockedAmount  int64
}

// NewActivityStatsDao 创建活动统计 DAO 实例
func NewActivityStatsDao(db *ent.Client, sqlDB *sql.DB) *ActivityStatsDao {
	return &ActivityStatsDao{db: db, sqlDB: sqlDB}
}

// GetActivityStats 按 operator_code + activity_ids 批量聚合活动统计
// 单批最多 200 个活动 ID（由调用方保证）。
func (d *ActivityStatsDao) GetActivityStats(ctx context.Context, operatorCode string, activityIDs []int64) ([]*ActivityStatRow, error) {
	if len(activityIDs) == 0 {
		return nil, nil
	}

	// 构建 IN 占位符
	placeholders := make([]string, len(activityIDs))
	args := make([]interface{}, 0, len(activityIDs)+1)
	args = append(args, operatorCode)
	for i, id := range activityIDs {
		placeholders[i] = "?"
		args = append(args, id)
	}

	query := fmt.Sprintf(`
SELECT
    activity_id,
    SUM(unclaimed_amount)     AS unclaimed_amount,
    SUM(pending_audit_amount) AS pending_audit_amount,
    SUM(rejected_amount)      AS rejected_amount,
    SUM(claimed_amount)       AS claimed_amount,
    SUM(claimed_order_count)  AS claimed_order_count,
    SUM(claim_member_count)   AS claim_member_count,
    SUM(expired_amount)       AS expired_amount,
    SUM(risk_blocked_amount)  AS risk_blocked_amount
FROM activity_order_stats_delta
WHERE operator_code = ? AND activity_id IN (%s)
GROUP BY activity_id`, strings.Join(placeholders, ","))

	rows, err := d.sqlDB.QueryContext(ctx, query, args...)
	if err != nil {
		logx.WithContext(ctx).Errorf("[GetActivityStats] query failed: %v", err)
		return nil, err
	}
	defer rows.Close()

	var result []*ActivityStatRow
	for rows.Next() {
		row := &ActivityStatRow{}
		if err := rows.Scan(
			&row.ActivityID,
			&row.UnclaimedAmount,
			&row.PendingAuditAmount,
			&row.RejectedAmount,
			&row.ClaimedAmount,
			&row.ClaimedOrderCount,
			&row.ClaimMemberCount,
			&row.ExpiredAmount,
			&row.RiskBlockedAmount,
		); err != nil {
			logx.WithContext(ctx).Errorf("[GetActivityStats] scan failed: %v", err)
			return nil, err
		}
		result = append(result, row)
	}
	if err := rows.Err(); err != nil {
		logx.WithContext(ctx).Errorf("[GetActivityStats] rows err: %v", err)
		return nil, err
	}
	return result, nil
}
