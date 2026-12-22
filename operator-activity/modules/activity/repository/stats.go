package repository

import (
	"context"

	"oa.98ent.com/p9/operator-activity/ent"
	"oa.98ent.com/p9/operator-activity/ent/activitystats"
	"oa.98ent.com/p9/operator-activity/ent/activitystatsclaimer"
	"oa.98ent.com/p9/operator-activity/pkg/database"
)

// ActivityStats 活动领取统计视图
type ActivityStats struct {
	OperatorCode       string
	ActivityID         int64
	ClaimMemberCount   int64
	ClaimedAmount      int64
	ClaimedOrderCount  int64
	UnclaimedAmount    int64
	ExpiredAmount      int64
	RejectedAmount     int64
	PendingAuditAmount int64
	RiskBlockedAmount  int64
}

func activityStatsFromEnt(row *ent.ActivityStats) *ActivityStats {
	if row == nil {
		return &ActivityStats{}
	}
	return &ActivityStats{
		OperatorCode:       row.OperatorCode,
		ActivityID:         row.ActivityID,
		ClaimMemberCount:   row.ClaimMemberCount,
		ClaimedAmount:      row.ClaimedAmount,
		ClaimedOrderCount:  row.ClaimedOrderCount,
		UnclaimedAmount:    row.UnclaimedAmount,
		ExpiredAmount:      row.ExpiredAmount,
		RejectedAmount:     row.RejectedAmount,
		PendingAuditAmount: row.PendingAuditAmount,
		RiskBlockedAmount:  row.RiskBlockedAmount,
	}
}

// GetPromoStat 查询活动统计；无记录时返回零值
func (r *Repository) GetActivityStats(activityID int64) (*ActivityStats, error) {
	return GetActivityStats(r.client, activityID)
}

// GetPromoStat 按活动 ID 查询统计
func GetActivityStats(client *ent.Client, activityID int64) (*ActivityStats, error) {
	if client == nil {
		return &ActivityStats{ActivityID: activityID}, nil
	}
	row, err := client.ActivityStats.Query().Where(activitystats.ActivityID(activityID)).Only(context.Background())
	if ent.IsNotFound(err) {
		return &ActivityStats{ActivityID: activityID}, nil
	}
	if err != nil {
		return nil, err
	}
	return activityStatsFromEnt(row), nil
}

// GetActivityStatsByIDs 按活动 ID 批量查询统计；缺行不入 map（调用方填 0）
func GetActivityStatsByIDs(ctx context.Context, client *ent.Client, activityIDs []int64) (map[int64]*ActivityStats, error) {
	out := make(map[int64]*ActivityStats, len(activityIDs))
	if client == nil || len(activityIDs) == 0 {
		return out, nil
	}
	rows, err := client.ActivityStats.Query().
		Where(activitystats.ActivityIDIn(activityIDs...)).
		All(ctx)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		out[row.ActivityID] = activityStatsFromEnt(row)
	}
	return out, nil
}

// IncrPromoClaimed 订单到账后累加领取人数/金额（按 orderID 幂等，可安全重试）
func (r *Repository) IncrPromoClaimed(ctx context.Context, promoID int64, memberCode string, orderID, amount int64) error {
	return IncrPromoClaimed(ctx, r.client, promoID, memberCode, orderID, amount)
}

// IncrPromoClaimed 供 Worker Activity 等直接使用 *ent.Client 调用
func IncrPromoClaimed(ctx context.Context, client *ent.Client, promoID int64, memberCode string, orderID, amount int64) error {
	if client == nil || promoID <= 0 || orderID <= 0 || amount <= 0 {
		return nil
	}
	return database.WithTx(ctx, client, func(tx *ent.Tx) error {
		return IncrPromoClaimedTx(ctx, tx, promoID, memberCode, orderID, amount)
	})
}

// IncrPromoClaimedTx 在已有事务中累加领取统计
func IncrPromoClaimedTx(ctx context.Context, tx *ent.Tx, activityID int64, memberCode string, orderID, amount int64) error {
	if tx == nil || activityID <= 0 || memberCode == "" || orderID <= 0 || amount <= 0 {
		return nil
	}

	if _, err := tx.ActivityStatsOrder.Create().
		SetActivityOrderID(orderID).
		SetActivityID(activityID).
		SetMemberCode(memberCode).
		SetAmount(amount).
		Save(ctx); err != nil {
		if ent.IsConstraintError(err) {
			return nil
		}
		return err
	}
	// 是否新用户
	newUser := false
	// 判断会员该活动是否已经有领取过
	hasClaimered, err := tx.ActivityStatsClaimer.Query().Where(
		activitystatsclaimer.ActivityID(activityID),
		activitystatsclaimer.MemberCode(memberCode),
	).Exist(ctx)
	if err != nil {
		return err
	}
	if !hasClaimered {
		newUser = true
		if _, err := tx.ActivityStatsClaimer.Create().
			SetActivityID(activityID).
			SetMemberCode(memberCode).
			Save(ctx); err != nil {
			return err
		}
	}

	st, err := tx.ActivityStats.Query().
		Where(activitystats.ActivityID(activityID)).
		Only(ctx)
	if ent.IsNotFound(err) {
		memberCnt := int64(0)
		if newUser {
			memberCnt = 1
		}
		_, err = tx.ActivityStats.Create().
			SetActivityID(activityID).
			SetClaimMemberCount(memberCnt).
			SetClaimedAmount(amount).
			SetClaimedOrderCount(1).
			Save(ctx)
		if ent.IsConstraintError(err) {
			upd := tx.ActivityStats.Update().
				Where(activitystats.ActivityID(activityID)).
				AddClaimedAmount(amount).
				AddClaimedOrderCount(1)
			if newUser {
				upd = upd.AddClaimMemberCount(1)
			}
			return upd.Exec(ctx)
		}
		return err
	}
	if err != nil {
		return err
	}

	upd := tx.ActivityStats.UpdateOneID(st.ID).
		AddClaimedAmount(amount).
		AddClaimedOrderCount(1)
	if newUser {
		upd = upd.AddClaimMemberCount(1)
	}
	return upd.Exec(ctx)
}

// IncrPromoExpired 订单过期后累加已过期金额（按 orderID 幂等，可安全重试）
func (r *Repository) IncrPromoExpired(ctx context.Context, promoID int64, memberCode string, orderID, amount int64) error {
	return IncrPromoExpired(ctx, r.client, promoID, memberCode, orderID, amount)
}

// IncrPromoExpired 供 Worker / Consumer 等直接使用 *ent.Client 调用
func IncrPromoExpired(ctx context.Context, client *ent.Client, promoID int64, memberCode string, orderID, amount int64) error {
	if client == nil || promoID <= 0 || orderID <= 0 || amount <= 0 {
		return nil
	}
	return database.WithTx(ctx, client, func(tx *ent.Tx) error {
		return IncrPromoExpiredTx(ctx, tx, promoID, memberCode, orderID, amount)
	})
}

// IncrPromoExpiredTx 在已有事务中累加已过期金额（不计入领取人数/已领取金额）
func IncrPromoExpiredTx(ctx context.Context, tx *ent.Tx, activityID int64, memberCode string, orderID, amount int64) error {
	if tx == nil || activityID <= 0 || memberCode == "" || orderID <= 0 || amount <= 0 {
		return nil
	}

	if _, err := tx.ActivityStatsOrder.Create().
		SetActivityOrderID(orderID).
		SetActivityID(activityID).
		SetMemberCode(memberCode).
		SetAmount(amount).
		Save(ctx); err != nil {
		if ent.IsConstraintError(err) {
			return nil
		}
		return err
	}

	st, err := tx.ActivityStats.Query().
		Where(activitystats.ActivityID(activityID)).
		Only(ctx)
	if ent.IsNotFound(err) {
		_, err = tx.ActivityStats.Create().
			SetActivityID(activityID).
			SetExpiredAmount(amount).
			Save(ctx)
		if ent.IsConstraintError(err) {
			return tx.ActivityStats.Update().
				Where(activitystats.ActivityID(activityID)).
				AddExpiredAmount(amount).
				Exec(ctx)
		}
		return err
	}
	if err != nil {
		return err
	}

	return tx.ActivityStats.UpdateOneID(st.ID).
		AddExpiredAmount(amount).
		Exec(ctx)
}
