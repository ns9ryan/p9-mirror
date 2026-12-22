package activityservicelogic

import (
	"oa.98ent.com/p9/operator-activity/modules/activity/types"
	"oa.98ent.com/p9/operator-activity/pb/operatoractivityrpc/activitypb"
	"oa.98ent.com/p9/operator-activity/pkg/i18n"

	"oa.98ent.com/p9/common/xerr"
)

// checkInActivityInput 签到活动创建/编辑共用的校验入参
type checkInActivityInput struct {
	ApplyMode    int32                        // 参与模式: 仅允许 1 自动
	PayoutMode   int32                        // 派发模式: 仅允许 3 自动派发
	PayoutTiming int32                        // 派发时机: 仅允许 1 实时
	CycleMode    int32                        // 循环模式: 与签到方式联动
	Settings     *activitypb.ActivitySettings // 必须包含 check_in
}

// validateCheckInActivity 校验签到活动业务参数，Create/Update 均调用
// 按顺序执行，命中第一条即返回对应错误
func validateCheckInActivity(in *checkInActivityInput) error {
	// 规则1：settings.check_in 必填
	if in.Settings == nil || in.Settings.GetCheckIn() == nil {
		return xerr.BadRequest(i18n.CheckInSettingsRequired)
	}
	ci := in.Settings.GetCheckIn()

	// 规则2：check_in.mode 枚举合法
	switch types.CheckInMode(ci.GetMode()) {
	case types.CheckInConsecutive, types.CheckInCumulative:
	default:
		return xerr.BadRequest(i18n.CheckInInvalidMode)
	}

	// 规则3：check_in.reward_mode 枚举合法
	switch types.CheckInRewardMode(ci.GetRewardMode()) {
	case types.CheckInRewardTiered, types.CheckInRewardVipGroup:
	default:
		return xerr.BadRequest(i18n.CheckInInvalidRewardMode)
	}

	// 规则4：参与模式必须为自动参与
	if types.ApplyMode(in.ApplyMode) != types.ApplyAuto {
		return xerr.BadRequest(i18n.CheckInApplyModeAuto)
	}

	// 规则5：派发模式必须为自动派发
	if types.PayoutMode(in.PayoutMode) != types.PayoutAuto {
		return xerr.BadRequest(i18n.CheckInPayoutAuto)
	}

	// 规则6：派发时机必须为实时
	if types.PayoutTiming(in.PayoutTiming) != types.PayoutRealtime {
		return xerr.BadRequest(i18n.CheckInPayoutRealtime)
	}

	// 规则7：签到方式与循环模式联动校验
	// 签到活动 cycle_mode 仅有两种有效值：1 不循环，5 无限循环
	// 连续签到必须循环（cycle_mode=5）；累计签到不循环或循环均可（cycle_mode=1 或 5）
	cycleMode := types.CycleMode(in.CycleMode)
	checkInMode := types.CheckInMode(ci.GetMode())
	switch checkInMode {
	case types.CheckInConsecutive:
		// 连续签到：只允许无限循环
		if cycleMode != types.CycleInfinite {
			return xerr.BadRequest(i18n.CheckInCycleModeInvalid)
		}
	case types.CheckInCumulative:
		// 累计签到：允许不循环或无限循环
		if cycleMode != types.CycleNone && cycleMode != types.CycleInfinite {
			return xerr.BadRequest(i18n.CheckInCycleModeInvalid)
		}
	}

	return nil
}
