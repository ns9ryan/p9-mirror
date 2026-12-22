package repository

import (
	"context"
	"time"

	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/operator-activity/ent"
	"oa.98ent.com/p9/operator-activity/ent/activitycheckinrecord"
	"oa.98ent.com/p9/operator-activity/ent/predicate"
	"oa.98ent.com/p9/operator-activity/modules/activity/types"
	"oa.98ent.com/p9/operator-activity/pkg/database"
)

// CheckInRecordModel 签到记录 DTO
type CheckInRecordModel struct {
	ID                int64
	OperatorCode      string
	ActivityID        int64
	MemberCode        string
	MemberID          int64
	AgentID           int64
	CalendarDay       string // 签到日历日期 YYYY-MM-DD（测试模式为桶编号）
	CycleRound        int    // 第几个循环周期（从1开始）
	DayOfCycle        int    // 周期内第几天（1-based）
	ConsecutiveStreak int    // 当前连续签到天数（连续模式用；累计模式为0）
	CumulativeCount   int    // 当前周期内累计签到次数（累计模式用；连续模式为0）
	OrderNo           string // 关联奖励订单号
	SignedAt          time.Time // 签到时间（带时区）
	Status            int16  // 1=已签到(奖励已创建) 2=已签到(无奖励/条件未满足)
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

// CheckInRecordQuery 签到记录分页查询条件（后台管理用）
type CheckInRecordQuery struct {
	ActivityID   int64     // 活动ID，可选（零值不限）
	MemberID     int64     // 会员ID，可选（零值不限）
	MemberCode   string    // 会员编码，可选
	StartDate    time.Time // 起始时间（含），零值不限
	EndExclusive time.Time // 结束时间（排他上界），零值不限
	Page         int       // 页码，从1开始
	PageSize     int       // 每页数量
}

func checkinFromEnt(m *ent.ActivityCheckinRecord) *CheckInRecordModel {
	if m == nil {
		return nil
	}
	return &CheckInRecordModel{
		ID:                m.ID,
		OperatorCode:      m.OperatorCode,
		ActivityID:        m.ActivityID,
		MemberCode:        m.MemberCode,
		MemberID:          m.MemberID,
		AgentID:           m.AgentID,
		CalendarDay:       m.CalendarDay,
		CycleRound:        m.CycleRound,
		DayOfCycle:        m.DayOfCycle,
		ConsecutiveStreak: m.ConsecutiveStreak,
		CumulativeCount:   m.CumulativeCount,
		OrderNo:           m.OrderNo,
		SignedAt:          m.SignedAt,
		Status:            m.Status,
		CreatedAt:         m.CreatedAt,
		UpdatedAt:         m.UpdatedAt,
	}
}

// ExistsCheckInRecord 检查指定日历日是否已签到（幂等）
func (r *Repository) ExistsCheckInRecord(ctx context.Context, activityID int64, memberCode, calendarDay string) (bool, error) {
	return r.client.ActivityCheckinRecord.Query().
		Where(
			activitycheckinrecord.ActivityID(activityID),
			activitycheckinrecord.MemberCodeEQ(memberCode),
			activitycheckinrecord.CalendarDayEQ(calendarDay),
		).
		Exist(ctx)
}

// GetLatestCheckInRecord 获取会员最近一条签到记录（连续签到前驱判断）
func (r *Repository) GetLatestCheckInRecord(ctx context.Context, activityID int64, memberCode string) (*CheckInRecordModel, error) {
	row, err := r.client.ActivityCheckinRecord.Query().
		Where(
			activitycheckinrecord.ActivityID(activityID),
			activitycheckinrecord.MemberCodeEQ(memberCode),
		).
		Order(ent.Desc(activitycheckinrecord.FieldCreatedAt)).
		First(ctx)
	if ent.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return checkinFromEnt(row), nil
}

// CountCheckInRecordsInWindow 统计时间窗口 [windowStart, windowEnd) 内的签到次数（累计模式）
// 以记录创建时间（即签到时间）落入窗口为准；测试模式窗口由 DayDurationSec 分桶推导，同样成立
func (r *Repository) CountCheckInRecordsInWindow(ctx context.Context, activityID int64, memberCode string, windowStart, windowEnd time.Time) (int, error) {
	return r.client.ActivityCheckinRecord.Query().
		Where(
			activitycheckinrecord.ActivityID(activityID),
			activitycheckinrecord.MemberCodeEQ(memberCode),
			activitycheckinrecord.CreatedAtGTE(windowStart),
			activitycheckinrecord.CreatedAtLT(windowEnd),
		).
		Count(ctx)
}

// SaveCheckInRecord 写入签到记录（唯一键 (operator_code, activity_id, member_code, calendar_day) 兜底幂等）
// 返回 ent.IsConstraintError 时表示并发重复签到，调用方按"今日已签到"处理
func (r *Repository) SaveCheckInRecord(ctx context.Context, m *CheckInRecordModel) error {
	if m.OperatorCode == "" {
		m.OperatorCode = ctxdata.OperatorCodeFromCtx(ctx)
	}
	created, err := r.client.ActivityCheckinRecord.Create().
		SetOperatorCode(m.OperatorCode).
		SetActivityID(m.ActivityID).
		SetMemberCode(m.MemberCode).
		SetMemberID(m.MemberID).
		SetAgentID(m.AgentID).
		SetCalendarDay(m.CalendarDay).
		SetSignedAt(m.SignedAt).
		SetCycleRound(m.CycleRound).
		SetDayOfCycle(m.DayOfCycle).
		SetConsecutiveStreak(m.ConsecutiveStreak).
		SetCumulativeCount(m.CumulativeCount).
		SetOrderNo(m.OrderNo).
		SetStatus(m.Status).
		Save(ctx)
	if err != nil {
		return err
	}
	m.ID = created.ID
	m.CreatedAt = created.CreatedAt
	m.UpdatedAt = created.UpdatedAt
	return nil
}

// ListCheckInRecords 分页查询签到记录（后台管理用）
func (r *Repository) ListCheckInRecords(ctx context.Context, q CheckInRecordQuery) ([]*CheckInRecordModel, int, error) {
	var where []predicate.ActivityCheckinRecord
	if q.ActivityID > 0 {
		where = append(where, activitycheckinrecord.ActivityID(q.ActivityID))
	}
	if q.MemberID > 0 {
		where = append(where, activitycheckinrecord.MemberID(q.MemberID))
	}
	if q.MemberCode != "" {
		where = append(where, activitycheckinrecord.MemberCodeEQ(q.MemberCode))
	}
	if !q.StartDate.IsZero() {
		where = append(where, activitycheckinrecord.SignedAtGTE(q.StartDate))
	}
	if !q.EndExclusive.IsZero() {
		where = append(where, activitycheckinrecord.SignedAtLT(q.EndExclusive))
	}

	total, err := r.client.ActivityCheckinRecord.Query().
		Where(where...).
		Count(ctx)
	if err != nil {
		return nil, 0, err
	}
	if total == 0 {
		return []*CheckInRecordModel{}, 0, nil
	}

	if q.Page < 1 {
		q.Page = 1
	}
	if q.PageSize < 1 || q.PageSize > 200 {
		q.PageSize = 20
	}
	rows, err := r.client.ActivityCheckinRecord.Query().
		Where(where...).
		Order(ent.Desc(activitycheckinrecord.FieldCreatedAt)).
		Offset((q.Page - 1) * q.PageSize).
		Limit(q.PageSize).
		All(ctx)
	if err != nil {
		return nil, 0, err
	}
	result := make([]*CheckInRecordModel, 0, len(rows))
	for _, row := range rows {
		result = append(result, checkinFromEnt(row))
	}
	return result, total, nil
}

// ListCheckInRecordsByRound 查询指定周期内的签到记录（GetCheckInInfo 组装日历用）
func (r *Repository) ListCheckInRecordsByRound(ctx context.Context, activityID int64, memberCode string, cycleRound int) ([]*CheckInRecordModel, error) {
	rows, err := r.client.ActivityCheckinRecord.Query().
		Where(
			activitycheckinrecord.ActivityID(activityID),
			activitycheckinrecord.MemberCodeEQ(memberCode),
			activitycheckinrecord.CycleRoundEQ(cycleRound),
		).
		Order(ent.Asc(activitycheckinrecord.FieldDayOfCycle)).
		All(ctx)
	if err != nil {
		return nil, err
	}
	result := make([]*CheckInRecordModel, 0, len(rows))
	for _, row := range rows {
		result = append(result, checkinFromEnt(row))
	}
	return result, nil
}

// GetCheckInRecordByDay 查询指定日历日的签到记录（不存在返回 nil, nil）
func (r *Repository) GetCheckInRecordByDay(ctx context.Context, activityID int64, memberCode, calendarDay string) (*CheckInRecordModel, error) {
	row, err := r.client.ActivityCheckinRecord.Query().
		Where(
			activitycheckinrecord.ActivityID(activityID),
			activitycheckinrecord.MemberCodeEQ(memberCode),
			activitycheckinrecord.CalendarDayEQ(calendarDay),
		).
		Only(ctx)
	if ent.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return checkinFromEnt(row), nil
}

// PublishCheckInEvent 发布签到 Kafka 事件（转发给 KafkaPublisher）
func (r *Repository) PublishCheckInEvent(ctx context.Context, payload *types.CheckInPayload) error {
	if r.publisher == nil {
		return nil
	}
	return r.publisher.PublishCheckInEvent(ctx, payload)
}

// UpdateCheckInRecordOrder 更新签到记录关联的奖励订单号（引擎建单后回填）
func (r *Repository) UpdateCheckInRecordOrder(ctx context.Context, recordID int64, orderNo string, status int16) error {
	return database.WithTx(ctx, r.client, func(tx *ent.Tx) error {
		return tx.ActivityCheckinRecord.UpdateOneID(recordID).
			SetOrderNo(orderNo).
			SetStatus(status).
			Exec(ctx)
	})
}
