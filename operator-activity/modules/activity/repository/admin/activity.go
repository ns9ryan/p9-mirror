package admin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"entgo.io/ent/dialect/sql"

	"oa.98ent.com/p9/common/audit"
	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/common/paging"
	"oa.98ent.com/p9/operator-activity/ent"
	"oa.98ent.com/p9/operator-activity/ent/activity"
	"oa.98ent.com/p9/operator-activity/ent/activityi18n"
	"oa.98ent.com/p9/operator-activity/ent/predicate"
	"oa.98ent.com/p9/operator-activity/modules/activity/repository"
	activitycache "oa.98ent.com/p9/operator-activity/modules/activity/repository/cache"
	"oa.98ent.com/p9/operator-activity/modules/activity/types"
	"oa.98ent.com/p9/operator-activity/pkg/database"
)

// ErrActivityNotDraft 非草稿状态不可编辑/发布
var ErrActivityNotDraft = errors.New("activity not draft")

// ErrCheckInActivityOngoing 同一分站同时只能有一个进行中的签到活动
var ErrCheckInActivityOngoing = errors.New("checkin activity already ongoing")

// ErrActivityClosed 已关闭活动不可修改自动审核配置
var ErrActivityClosed = errors.New("activity closed")

// ErrInvalidAutoAuditMaxAmt 自动审核金额上限非法
var ErrInvalidAutoAuditMaxAmt = errors.New("invalid auto audit max amt")

// ErrDepositRewardTypeConflict 同充值类型在草稿/进行中已存在
var ErrDepositRewardTypeConflict = errors.New("deposit reward type already active")

// ErrOngoingTypeImmutable 进行中不可改活动类型或充值类型
var ErrOngoingTypeImmutable = errors.New("ongoing activity type is immutable")

// ErrInvalidDepositRewardType 充值奖励类型非法
var ErrInvalidDepositRewardType = errors.New("invalid deposit reward type")

// ErrImmutableFieldChanged 进行中的签到活动仅允许修改规定的17个字段
var ErrImmutableFieldChanged = errors.New("immutable field changed")

// ActivityI18nInput 活动国际化写入参数
type ActivityI18nInput struct {
	Lang        string
	Name        string
	Rule        string
	Description string
	Image       string
}

// ListActivityParams 活动列表查询参数
type ListActivityParams struct {
	Page     int64
	PageSize int64
	Id       *int64
	Name     string
	Type     *int32
	Client   *int64
	Status   *int32
	Lang     string
}

// ActivityStatsListRow 活动统计列表行
type ActivityStatsListRow struct {
	ID                 int64
	Name               string
	Type               types.ActivityType
	Status             types.ActivityStatus
	OpenAt             *time.Time
	CloseAt            *time.Time
	IsPermanent        bool
	ClaimMemberCount   int64
	ClaimedAmount      int64
	UnclaimedAmount    int64
	ExpiredAmount      int64
	RejectedAmount     int64
	PendingAuditAmount int64
	RiskBlockedAmount  int64
}

// ActivityListRow 活动列表行
type ActivityListRow struct {
	ID                 int64
	Type               types.ActivityType
	Status             types.ActivityStatus
	Name               string
	Image              string
	AllowedClients     []int64
	OpenAt             *time.Time
	CloseAt            *time.Time
	ReleaseAt          *time.Time
	SortWeight         int
	ShowInList         bool
	UpdatedAt          time.Time
	AutoAudit          bool
	AutoAuditMaxAmt    int64
	AllowedFixedLevel  []int64
	AllowedAutoLevel   []int64
	WageringMultiplier int
	AllowedGameIds     []int64
	IsPermanent        bool
	CreatedAt          time.Time
	CreateUid          int64
	UpdateUid          int64
	Section            types.ActivitySection
}

// HasActiveDepositByRewardType 同站是否已有草稿/进行中的同充值类型活动。
// operator_code 从上下文获取；excludeID>0 时排除自身（Update/Publish 用）。
func (s *AdminService) HasActiveDepositByRewardType(ctx context.Context, rewardType types.DepositRewardType, excludeID int64) (bool, error) {
	operatorCode := ctxdata.OperatorCodeFromCtx(ctx)
	if operatorCode == "" {
		return false, fmt.Errorf("operator code missing in context")
	}
	if !validDepositRewardType(rewardType) {
		return false, ErrInvalidDepositRewardType
	}

	q := s.db.Activity.Query().Where(
		activity.TypeEQ(int(types.ActivityTypeDeposit)),
		activity.StatusIn(int(types.ActivityStatusDraft), int(types.ActivityStatusOngoing)),
		activity.OperatorCodeEQ(operatorCode),
		predicate.Activity(func(sel *sql.Selector) {
			col := sel.C(activity.FieldSettings)
			sel.Where(sql.P(func(b *sql.Builder) {
				b.WriteString("(").WriteString(col).WriteString("->>'deposit_reward_type') = ")
				b.Arg(strconv.Itoa(int(rewardType)))
			}))
		}),
	)
	if excludeID > 0 {
		q = q.Where(activity.IDNEQ(excludeID))
	}
	n, err := q.Count(ctx)
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

// 验证活动充值类型有效性
func validDepositRewardType(t types.DepositRewardType) bool {
	switch t {
	case types.DepositFirst, types.DepositSecond, types.DepositCumulative, types.DepositSingle:
		return true
	default:
		return false
	}
}

// 从活动设置中获取充值奖励类型
func depositRewardTypeFromSettings(settings string) (types.DepositRewardType, error) {
	var cfg types.ActivitySettings
	if err := json.Unmarshal([]byte(defaultJSONObject(settings)), &cfg); err != nil {
		return 0, err
	}
	return cfg.DepositRewardType, nil
}

// 确保充值奖励类型唯一
func ensureDepositRewardTypeUnique(ctx context.Context, s *AdminService, settings string, excludeID int64) error {
	rt, err := depositRewardTypeFromSettings(settings)
	if err != nil {
		return ErrInvalidDepositRewardType
	}
	if !validDepositRewardType(rt) {
		return ErrInvalidDepositRewardType
	}
	exists, err := s.HasActiveDepositByRewardType(ctx, rt, excludeID)
	if err != nil {
		return err
	}
	if exists {
		return ErrDepositRewardTypeConflict
	}
	return nil
}

// CreateActivity 事务创建活动及国际化配置
func (s *AdminService) CreateActivity(ctx context.Context, m *repository.ActivityModel, i18nList []ActivityI18nInput) (int64, error) {
	if m != nil && m.Type == types.ActivityTypeDeposit {
		if err := ensureDepositRewardTypeUnique(ctx, s, m.Settings, 0); err != nil {
			return 0, err
		}
	}

	var id int64
	err := database.WithTx(ctx, s.db, func(tx *ent.Tx) error {
		c := tx.Activity.Create().
			SetType(int(m.Type)).
			SetStatus(int(m.Status)).
			SetApplyMode(int(m.ApplyMode)).
			SetCycleMode(int(m.CycleMode)).
			SetIsPermanent(m.IsPermanent).
			SetAllowedFixedLevel(nilToEmpty(m.AllowedFixedLevel)).
			SetAllowedAutoLevel(nilToEmpty(m.AllowedAutoLevel)).
			SetAllowedClients(nilToEmpty(m.AllowedClients)).
			SetAllowedGameIds(nilToEmpty(m.AllowedGameIds)).
			SetAllowedAgentIds(nilToEmpty(m.AllowedAgentIds)).
			SetApplyLimit(nilToEmpty(m.ApplyLimit)).
			SetClaimLimit(nilToEmpty(m.ClaimLimit)).
			SetNillableOpenAt(m.OpenAt).
			SetNillableCloseAt(m.CloseAt).
			SetNillableReleaseAt(m.ReleaseAt).
			SetAutoAudit(m.AutoAudit).
			SetAutoAuditMaxAmt(m.AutoAuditMaxAmt).
			SetWageringMultiplier(m.WageringMultiplier).
			SetWageringBase(int(m.WageringBase)).
			SetPayoutMode(int(m.PayoutMode)).
			SetPayoutTiming(int(m.PayoutTiming)).
			SetSection(int(m.Section)).
			SetClaimExpireSec(m.ClaimExpireSec).
			SetSettings(defaultJSONObject(m.Settings)).
			SetShowInList(m.ShowInList).
			SetShowInSidebar(m.ShowInSidebar).
			SetCreateUID(m.CreateUid).
			SetUpdateUID(m.CreateUid).
			SetSortWeight(m.SortWeight)

		row, err := c.Save(ctx)
		if err != nil {
			return fmt.Errorf("create activity: %w", err)
		}
		id = row.ID

		for _, item := range i18nList {
			if item.Lang == "" {
				continue
			}
			if _, err := tx.ActivityI18n.Create().
				SetActivityID(id).
				SetLang(item.Lang).
				SetName(item.Name).
				SetRule(item.Rule).
				SetDescription(item.Description).
				SetImage(item.Image).
				Save(ctx); err != nil {
				return fmt.Errorf("create activity i18n: %w", err)
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}

	if m.Status == types.ActivityStatusOngoing {
		activitycache.DelOngoingActivitiesCache(m.OperatorCode, m.Type)
	}
	return id, nil
}

// GetActivityDetail 管理端获取活动详情（含 i18n）
// 注：现有 GetActivity 返回运行时 types.Activity，签名冲突故使用本命名。
func (s *AdminService) GetActivityDetail(ctx context.Context, id int64) (*repository.ActivityModel, []ActivityI18nInput, error) {
	row, err := s.db.Activity.Query().
		Where(activity.IDEQ(id)).
		WithI18ns().
		Only(ctx)
	if err != nil {
		return nil, nil, err
	}

	i18nList := make([]ActivityI18nInput, 0, len(row.Edges.I18ns))
	for _, item := range row.Edges.I18ns {
		if item == nil {
			continue
		}
		i18nList = append(i18nList, ActivityI18nInput{
			Lang:        item.Lang,
			Name:        item.Name,
			Rule:        item.Rule,
			Description: item.Description,
			Image:       item.Image,
		})
	}
	return repository.ActivityFromEnt(row), i18nList, nil
}

// ListActivities 管理端分页查询活动列表
func (s *AdminService) ListActivities(ctx context.Context, params ListActivityParams) ([]ActivityListRow, int64, error) {
	offset, limit, ok := paging.OffsetLimit(params.Page, params.PageSize)
	if !ok {
		return nil, 0, fmt.Errorf("invalid page")
	}
	// 国际化语言，为空则使用系统语言
	lang := strings.TrimSpace(params.Lang)

	q := s.db.Activity.Query()

	if params.Id != nil && *params.Id > 0 {
		q = q.Where(activity.IDEQ(*params.Id))
	}
	name := strings.TrimSpace(params.Name)
	if name != "" {
		q = q.Where(activity.HasI18nsWith(
			activityi18n.LangEQ(lang),
			activityi18n.NameContainsFold(name),
		))
	}
	if params.Type != nil {
		q = q.Where(activity.TypeEQ(int(*params.Type)))
	}
	if params.Status != nil && *params.Status > 0 {
		q = q.Where(activity.StatusEQ(int(*params.Status)))
	}
	if params.Client != nil {
		q = q.Where(allowedClientsContainsOrEmpty(*params.Client))
	}

	total, err := q.Clone().Count(ctx)
	if err != nil {
		return nil, 0, err
	}
	if total == 0 {
		return []ActivityListRow{}, 0, nil
	}

	rows, err := q.
		WithI18ns(func(iq *ent.ActivityI18nQuery) {
			iq.Where(activityi18n.LangEQ(lang))
		}).
		Order(activity.BySortWeight(sql.OrderDesc()), activity.ByID(sql.OrderDesc())).
		Offset(offset).
		Limit(limit).
		All(ctx)
	if err != nil {
		return nil, 0, err
	}

	list := make([]ActivityListRow, 0, len(rows))
	for _, row := range rows {
		displayName := ""
		displayImage := ""
		if len(row.Edges.I18ns) > 0 && row.Edges.I18ns[0] != nil {
			displayName = row.Edges.I18ns[0].Name
			displayImage = row.Edges.I18ns[0].Image
		}
		list = append(list, ActivityListRow{
			ID:                 row.ID,
			Type:               types.ActivityType(row.Type),
			Status:             types.ActivityStatus(row.Status),
			Name:               displayName,
			Image:              displayImage,
			AllowedClients:     row.AllowedClients,
			OpenAt:             row.OpenAt,
			CloseAt:            row.CloseAt,
			ReleaseAt:          row.ReleaseAt,
			SortWeight:         row.SortWeight,
			ShowInList:         row.ShowInList,
			UpdatedAt:          row.UpdatedAt,
			AutoAudit:          row.AutoAudit,
			AutoAuditMaxAmt:    row.AutoAuditMaxAmt,
			AllowedFixedLevel:  row.AllowedFixedLevel,
			AllowedAutoLevel:   row.AllowedAutoLevel,
			WageringMultiplier: row.WageringMultiplier,
			AllowedGameIds:     row.AllowedGameIds,
			IsPermanent:        row.IsPermanent,
			CreatedAt:          row.CreatedAt,
			CreateUid:          row.CreateUID,
			UpdateUid:          row.UpdateUID,
			Section:            types.ActivitySection(row.Section),
		})
	}
	return list, int64(total), nil
}

// ListActivityStats 管理端分页查询活动统计列表
func (s *AdminService) ListActivityStats(ctx context.Context, params ListActivityParams) ([]ActivityStatsListRow, int64, error) {
	rows, total, err := s.ListActivities(ctx, params)
	if err != nil {
		return nil, 0, err
	}
	if total == 0 || len(rows) == 0 {
		return []ActivityStatsListRow{}, total, nil
	}

	ids := make([]int64, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	statsMap, err := repository.GetActivityStatsByIDs(ctx, s.db, ids)
	if err != nil {
		return nil, 0, err
	}

	list := make([]ActivityStatsListRow, 0, len(rows))
	for _, row := range rows {
		item := ActivityStatsListRow{
			ID:          row.ID,
			Name:        row.Name,
			Type:        row.Type,
			Status:      row.Status,
			OpenAt:      row.OpenAt,
			CloseAt:     row.CloseAt,
			IsPermanent: row.IsPermanent,
		}
		if st, ok := statsMap[row.ID]; ok && st != nil {
			item.ClaimMemberCount = st.ClaimMemberCount
			item.ClaimedAmount = st.ClaimedAmount
			item.UnclaimedAmount = st.UnclaimedAmount
			item.ExpiredAmount = st.ExpiredAmount
			item.RejectedAmount = st.RejectedAmount
			item.PendingAuditAmount = st.PendingAuditAmount
			item.RiskBlockedAmount = st.RiskBlockedAmount
		}
		list = append(list, item)
	}
	return list, total, nil
}

// UpdateActivity 编辑活动：仅草稿可改；主表更新并整批替换 i18n
func (s *AdminService) UpdateActivity(ctx context.Context, m *repository.ActivityModel, i18nList []ActivityI18nInput, snapshots *audit.Snapshots) error {
	if m == nil || m.ID <= 0 {
		return fmt.Errorf("invalid activity id")
	}

	row, err := s.db.Activity.Get(ctx, m.ID)
	if err != nil {
		return err
	}
	// 已结束状态不可以编辑
	if row.Status == int(types.ActivityStatusClosed) {
		return ErrActivityClosed
	}

	// 进行中：禁止改活动类型与充值类型
	if row.Status == int(types.ActivityStatusOngoing) {
		if types.ActivityType(row.Type) != m.Type {
			return ErrOngoingTypeImmutable
		}
		if types.ActivityType(row.Type) == types.ActivityTypeDeposit {
			oldRT, err := depositRewardTypeFromSettings(row.Settings)
			if err != nil {
				return err
			}
			newRT, err := depositRewardTypeFromSettings(m.Settings)
			if err != nil {
				return ErrInvalidDepositRewardType
			}
			if oldRT != newRT {
				return ErrOngoingTypeImmutable
			}
		}
	}

	if m.Type == types.ActivityTypeDeposit {
		if err := ensureDepositRewardTypeUnique(ctx, s, m.Settings, m.ID); err != nil {
			return err
		}
	}
	isOngoing := row.Status == int(types.ActivityStatusOngoing)
	isCheckIn := types.ActivityType(row.Type) == types.ActivityTypeCheckIn

	txErr := database.WithTx(ctx, s.db, func(tx *ent.Tx) error {
		query := tx.Activity.Query().Where(activity.IDEQ(m.ID), activity.OperatorCodeEQ(m.OperatorCode))
		if snapshots != nil {
			query.WithI18ns()
		}
		row, err := query.Only(ctx)
		if err != nil {
			return err
		}
		if row.Status == int(types.ActivityStatusClosed) {
			return ErrActivityClosed
		}
		if snapshots != nil {
			snapshots.TargetID = audit.Resource(audit.TargetActivity, row.ID).TargetID
			snapshots.Before = activitySnapshot(row)
			var names []ActivityI18nInput
			for _, item := range row.Edges.I18ns {
				names = append(names, ActivityI18nInput{Lang: item.Lang, Name: item.Name})
			}
			snapshots.Before["name"] = AuditActivityName(names)
		}

		// 进行中签到活动：在事务内用最新行数据比对不可变字段
		if isOngoing && isCheckIn {
			if err := validateCheckInImmutableFields(m, row); err != nil {
				return err
			}
		}

		// 活动状态保持不变
		// targetStatus := types.ActivityStatusDraft
		// targetStatus := types.ActivityStatus(row.Status)

		u := tx.Activity.UpdateOneID(m.ID).
			SetType(int(m.Type)).
			// SetStatus(int(targetStatus)).
			SetApplyMode(int(m.ApplyMode)).
			SetCycleMode(int(m.CycleMode)).
			SetIsPermanent(m.IsPermanent).
			SetAllowedFixedLevel(nilToEmpty(m.AllowedFixedLevel)).
			SetAllowedAutoLevel(nilToEmpty(m.AllowedAutoLevel)).
			SetAllowedClients(nilToEmpty(m.AllowedClients)).
			SetAllowedGameIds(nilToEmpty(m.AllowedGameIds)).
			SetAllowedAgentIds(nilToEmpty(m.AllowedAgentIds)).
			SetApplyLimit(nilToEmpty(m.ApplyLimit)).
			SetClaimLimit(nilToEmpty(m.ClaimLimit)).
			SetNillableOpenAt(m.OpenAt).
			SetNillableCloseAt(m.CloseAt).
			// SetNillableReleaseAt(m.ReleaseAt).
			SetAutoAudit(m.AutoAudit).
			SetAutoAuditMaxAmt(m.AutoAuditMaxAmt).
			SetWageringMultiplier(m.WageringMultiplier).
			SetWageringBase(int(m.WageringBase)).
			SetPayoutMode(int(m.PayoutMode)).
			SetPayoutTiming(int(m.PayoutTiming)).
			SetSection(int(m.Section)).
			SetClaimExpireSec(m.ClaimExpireSec).
			SetSettings(defaultJSONObject(m.Settings)).
			SetShowInList(m.ShowInList).
			SetShowInSidebar(m.ShowInSidebar).
			SetUpdateUID(m.UpdateUid).
			SetSortWeight(m.SortWeight).
			AddVersion(1)

		// 清空时间字段：永久活动或显式置空时需要 Clear
		if m.OpenAt == nil {
			u.ClearOpenAt()
		}
		if m.CloseAt == nil {
			u.ClearCloseAt()
		}
		if m.ReleaseAt == nil && !(isOngoing && isCheckIn) {
			// u.ClearReleaseAt()
		}

		updated, err := u.Save(ctx)
		if err != nil {
			return fmt.Errorf("update activity: %w", err)
		}

		if _, err := tx.ActivityI18n.Delete().
			Where(activityi18n.ActivityIDEQ(m.ID)).
			Exec(ctx); err != nil {
			return fmt.Errorf("delete activity i18n: %w", err)
		}

		for _, item := range i18nList {
			if item.Lang == "" {
				continue
			}
			if _, err := tx.ActivityI18n.Create().
				SetActivityID(m.ID).
				SetLang(item.Lang).
				SetName(item.Name).
				SetRule(item.Rule).
				SetDescription(item.Description).
				SetImage(item.Image).
				Save(ctx); err != nil {
				return fmt.Errorf("create activity i18n: %w", err)
			}
		}
		if snapshots != nil {
			snapshots.After = activitySnapshot(updated)
			snapshots.After["name"] = AuditActivityName(i18nList)
		}
		return nil
	})
	if txErr != nil {
		return txErr
	}
	if isOngoing && isCheckIn {
		activitycache.DelOngoingActivitiesCache(m.OperatorCode, types.ActivityTypeCheckIn)
	}
	return nil
}

// UpdateAutoAudit 修改活动自动审核配置（草稿/进行中可改；已关闭不可改）
// operatorCode、updateUID 从上下文获取。
func (s *AdminService) UpdateAutoAudit(ctx context.Context, id int64, autoAudit bool, autoAuditMaxAmt int64, snapshots *audit.Snapshots) error {
	if autoAuditMaxAmt < 0 {
		return ErrInvalidAutoAuditMaxAmt
	}

	operatorCode := ctxdata.OperatorCodeFromCtx(ctx)
	updateUID := ctxdata.UserIDFromCtx(ctx)

	row, err := s.db.Activity.Query().Where(activity.IDEQ(id), activity.OperatorCodeEQ(operatorCode)).Only(ctx)
	if err != nil {
		return err
	}
	if snapshots != nil {
		snapshots.TargetID = audit.Resource(audit.TargetActivity, row.ID).TargetID
		snapshots.Before = map[string]any{"autoAudit": row.AutoAudit, "autoAuditMaxAmt": row.AutoAuditMaxAmt, "_display": autoAuditDisplay(row.AutoAudit)}
	}
	if row.Status == int(types.ActivityStatusClosed) {
		return ErrActivityClosed
	}

	wasOngoing := row.Status == int(types.ActivityStatusOngoing)
	activityType := types.ActivityType(row.Type)

	updated, err := s.db.Activity.UpdateOneID(id).
		SetAutoAudit(autoAudit).
		SetAutoAuditMaxAmt(autoAuditMaxAmt).
		SetUpdateUID(updateUID).
		AddVersion(1).
		Save(ctx)
	if err != nil {
		return err
	}
	if snapshots != nil {
		snapshots.After = map[string]any{"autoAudit": updated.AutoAudit, "autoAuditMaxAmt": updated.AutoAuditMaxAmt, "_display": autoAuditDisplay(updated.AutoAudit)}
	}

	if wasOngoing {
		activitycache.DelOngoingActivitiesCache(operatorCode, activityType)
	}
	return nil
}

// CloseActivity 关闭活动；已关闭幂等成功
func (s *AdminService) CloseActivity(ctx context.Context, id int64, operatorCode string, snapshots *audit.Snapshots) error {
	row, err := s.db.Activity.Query().Where(activity.IDEQ(id), activity.OperatorCodeEQ(operatorCode)).Only(ctx)
	if err != nil {
		return err
	}
	if snapshots != nil {
		snapshots.TargetID = audit.Resource(audit.TargetActivity, row.ID).TargetID
		snapshots.Before = map[string]any{"status": row.Status}
	}
	if row.Status == int(types.ActivityStatusClosed) {
		if snapshots != nil {
			snapshots.After = snapshots.Before
		}
		return nil
	}

	wasOngoing := row.Status == int(types.ActivityStatusOngoing)
	activityType := types.ActivityType(row.Type)

	updated, err := s.db.Activity.UpdateOneID(id).
		SetStatus(int(types.ActivityStatusClosed)).
		Save(ctx)
	if err != nil {
		return err
	}
	if snapshots != nil {
		snapshots.After = map[string]any{"status": updated.Status}
	}

	if wasOngoing {
		activitycache.DelOngoingActivitiesCache(operatorCode, activityType)
	}
	return nil
}

// PublishActivity 发布活动：仅草稿可发布为进行中
func (s *AdminService) PublishActivity(ctx context.Context, id int64, operatorCode string, updateUID int64, snapshots *audit.Snapshots) error {
	row, err := s.db.Activity.Query().Where(activity.IDEQ(id), activity.OperatorCodeEQ(operatorCode)).Only(ctx)
	if err != nil {
		return err
	}
	if snapshots != nil {
		snapshots.TargetID = audit.Resource(audit.TargetActivity, row.ID).TargetID
		snapshots.Before = map[string]any{"status": row.Status}
	}
	if row.Status != int(types.ActivityStatusDraft) {
		return ErrActivityNotDraft
	}

	activityType := types.ActivityType(row.Type)

	// 签到活动：同一分站同时只能有一个进行中
	if activityType == types.ActivityTypeCheckIn {
		count, err := s.db.Activity.Query().
			Where(
				activity.TypeEQ(int(types.ActivityTypeCheckIn)),
				activity.StatusEQ(int(types.ActivityStatusOngoing)),
				activity.OperatorCodeEQ(operatorCode),
			).
			Count(ctx)
		if err != nil {
			return err
		}
		if count > 0 {
			return ErrCheckInActivityOngoing
		}
	}

	// 充值活动：防脏数据，排除自身后再查同充值类型是否已有草稿/进行中
	if activityType == types.ActivityTypeDeposit {
		if err := ensureDepositRewardTypeUnique(ctx, s, row.Settings, id); err != nil {
			return err
		}
	}

	now := time.Now()
	updated, err := s.db.Activity.UpdateOneID(id).
		SetStatus(int(types.ActivityStatusOngoing)).
		SetReleaseAt(now).
		SetUpdateUID(updateUID).
		Save(ctx)
	if err != nil {
		return err
	}
	if snapshots != nil {
		snapshots.After = map[string]any{"status": updated.Status}
	}

	activitycache.DelOngoingActivitiesCache(operatorCode, activityType)
	return nil
}

// allowedClientsContainsOrEmpty 空数组表示不限制，否则 JSON 包含 client
func allowedClientsContainsOrEmpty(clientID int64) predicate.Activity {
	return predicate.Activity(func(s *sql.Selector) {
		col := s.C(activity.FieldAllowedClients)
		s.Where(sql.P(func(b *sql.Builder) {
			b.WriteString("(").WriteString(col).WriteString(" = '[]'::jsonb OR ").WriteString(col).WriteString(" @> ")
			b.Arg(fmt.Sprintf("[%d]", clientID))
			b.WriteString("::jsonb)")
		}))
	})
}

func nilToEmpty(v []int64) []int64 {
	if v == nil {
		return []int64{}
	}
	return v
}

func defaultJSONObject(s string) string {
	if s == "" {
		return "{}"
	}
	return s
}
