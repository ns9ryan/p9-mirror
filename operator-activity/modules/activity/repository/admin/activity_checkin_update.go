package admin

import (
	"encoding/json"
	"reflect"
	"sort"

	"oa.98ent.com/p9/operator-activity/ent"
	"oa.98ent.com/p9/operator-activity/modules/activity/repository"
	"oa.98ent.com/p9/operator-activity/modules/activity/types"
)

// validateCheckInImmutableFields 比对进行中签到活动的不可变字段。
// m 为请求构建的新模型，row 为事务内 DB 当前行；任一不可变字段发生变化则返回 ErrImmutableFieldChanged。
func validateCheckInImmutableFields(m *repository.ActivityModel, row *ent.Activity) error {
	if int(m.ApplyMode) != row.ApplyMode {
		return ErrImmutableFieldChanged
	}
	if m.AutoAudit != row.AutoAudit {
		return ErrImmutableFieldChanged
	}
	if m.AutoAuditMaxAmt != row.AutoAuditMaxAmt {
		return ErrImmutableFieldChanged
	}
	if int(m.PayoutMode) != row.PayoutMode {
		return ErrImmutableFieldChanged
	}
	if int(m.PayoutTiming) != row.PayoutTiming {
		return ErrImmutableFieldChanged
	}
	if m.ClaimExpireSec != row.ClaimExpireSec {
		return ErrImmutableFieldChanged
	}
	if m.WageringMultiplier != row.WageringMultiplier {
		return ErrImmutableFieldChanged
	}
	if int(m.WageringBase) != row.WageringBase {
		return ErrImmutableFieldChanged
	}
	if m.ShowInSidebar != row.ShowInSidebar {
		return ErrImmutableFieldChanged
	}
	if m.SortWeight != row.SortWeight {
		return ErrImmutableFieldChanged
	}
	if !int64SliceSetEqual(m.AllowedAgentIds, row.AllowedAgentIds) {
		return ErrImmutableFieldChanged
	}
	return validateCheckInSettingsImmutable(m.Settings, row.Settings)
}

// int64SliceSetEqual 对两个 []int64 做集合相等比对（排序后逐元素比较；nil 与空视为相等）。
func int64SliceSetEqual(a, b []int64) bool {
	if len(a) != len(b) {
		return false
	}
	ac := append([]int64{}, a...)
	bc := append([]int64{}, b...)
	sort.Slice(ac, func(i, j int) bool { return ac[i] < ac[j] })
	sort.Slice(bc, func(i, j int) bool { return bc[i] < bc[j] })
	for i := range ac {
		if ac[i] != bc[i] {
			return false
		}
	}
	return true
}

// validateCheckInSettingsImmutable 仅比对 settings 中 check_in 以外的顶层子字段。
// 签到活动这些字段应为零值；若请求中携带非零值且与库中不一致则报错。
// 解析失败按"不可变字段发生变化"处理。
func validateCheckInSettingsImmutable(newJSON, oldJSON string) error {
	var newS, oldS types.ActivitySettings
	if err := json.Unmarshal([]byte(defaultJSONObject(newJSON)), &newS); err != nil {
		return ErrImmutableFieldChanged
	}
	if err := json.Unmarshal([]byte(defaultJSONObject(oldJSON)), &oldS); err != nil {
		return ErrImmutableFieldChanged
	}
	if newS.DepositRewardType != oldS.DepositRewardType {
		return ErrImmutableFieldChanged
	}
	if newS.BetClaimMode != oldS.BetClaimMode {
		return ErrImmutableFieldChanged
	}
	if newS.BonusMode != oldS.BonusMode {
		return ErrImmutableFieldChanged
	}
	if !reflect.DeepEqual(newS.RewardSchemas, oldS.RewardSchemas) {
		return ErrImmutableFieldChanged
	}
	if !reflect.DeepEqual(newS.ReferConfig, oldS.ReferConfig) {
		return ErrImmutableFieldChanged
	}
	if !reflect.DeepEqual(newS.LuckWheel, oldS.LuckWheel) {
		return ErrImmutableFieldChanged
	}
	return nil
}
