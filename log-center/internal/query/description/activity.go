// 本文件负责活动操作的变更描述。
package description

import (
	"encoding/json"
	"fmt"

	"oa.98ent.com/p9/common/audit"
	"oa.98ent.com/p9/log-center/internal/nums"
)

var activityDescriptionResources = map[string]descriptionResource{
	audit.TargetActivity: {
		label: "活动",
		fieldLabels: map[string]string{
			"name":               "名称",
			"type":               "活动类型",
			"status":             "状态",
			"applyMode":          "参与模式",
			"cycleMode":          "循环模式",
			"section":            "活动所属",
			"isPermanent":        "永久活动",
			"openAt":             "开始时间",
			"closeAt":            "结束时间",
			"releaseAt":          "发布时间",
			"autoAudit":          "自动审核",
			"autoAuditMaxAmt":    "自动审核金额上限",
			"wageringMultiplier": "洗码倍数",
			"wageringBase":       "洗码计算基数",
			"payoutMode":         "奖励派发模式",
			"payoutTiming":       "奖励派发时间",
			"claimExpireSec":     "领取有效期（秒）",
			"allowedClients":     "允许参与的客户端",
			"allowedFixedLevel":  "允许参与的固定层级",
			"allowedAutoLevel":   "允许参与的自动层级",
			"allowedGameIds":     "允许参与的游戏",
			"allowedAgentIds":    "允许参与的代理",
			"applyLimit":         "参与限制",
			"claimLimit":         "领取限制",
			"showInList":         "在活动列表展示",
			"showInSidebar":      "在侧边栏展示",
			"sortWeight":         "排序权重",
		},
		numberLabels: map[string]map[json.Number]string{
			"type": enumLabels(map[nums.ActivityType]string{
				nums.ActivityTypeDeposit:        "充值",
				nums.ActivityTypeWagering:       "洗码",
				nums.ActivityTypeReferralMember: "推荐会员",
				nums.ActivityTypeLuckyWheel:     "幸运转盘",
				nums.ActivityTypeAssist:         "助力",
				nums.ActivityTypeBlindBox:       "盲盒",
				nums.ActivityTypeNewbieBonus:    "新人彩金",
				nums.ActivityTypeUniversalAgent: "全民代理",
				nums.ActivityTypeRescueFund:     "救援金",
				nums.ActivityTypeLuckyBet:       "幸运注单",
				nums.ActivityTypeVIPBonus:       "VIP奖金",
				nums.ActivityTypeRedPacketRain:  "红包雨",
				nums.ActivityTypeImageTextAd:    "图文（广告）",
				nums.ActivityTypeCheckIn:        "签到",
			}),
			"status": enumLabels(map[nums.ActivityStatus]string{
				nums.ActivityStatusDraft:   "草稿",
				nums.ActivityStatusOngoing: "进行中",
				nums.ActivityStatusClosed:  "已结束",
			}),
			"applyMode": enumLabels(map[nums.ApplyMode]string{
				nums.ApplyAuto:   "自动参与",
				nums.ApplyManual: "手动参与",
			}),
			"section": enumLabels(map[nums.ActivitySection]string{
				nums.SectionLobby:      "大厅",
				nums.SectionElectronic: "电子",
				nums.SectionSports:     "体育",
			}),
			"cycleMode": enumLabels(map[nums.CycleMode]string{
				nums.CycleUnspecified: "未指定",
				nums.CycleNone:        "不循环",
				nums.CycleDaily:       "每日",
				nums.CycleWeekly:      "每周",
				nums.CycleMonthly:     "每月",
				nums.CycleInfinite:    "无限",
			}),
			"payoutMode": enumLabels(map[nums.PayoutMode]string{
				nums.PayoutManualExpireVoid: "手动领取过期作废",
				nums.PayoutManualExpireAuto: "手动领取过期自动领",
				nums.PayoutAuto:             "自动派发",
			}),
			"payoutTiming": enumLabels(map[nums.PayoutTiming]string{
				nums.PayoutRealtime: "实时",
				nums.PayoutNextDay:  "次日",
			}),
			"wageringBase": enumLabels(map[nums.WageringBase]string{
				nums.WageringBaseUnspecified:       "未指定",
				nums.WageringBasePrincipalAndBonus: "本金+赠送",
				nums.WageringBaseBonusOnly:         "仅赠送",
			}),
			"allowedClients": enumLabels(map[nums.ClientType]string{
				nums.ClientTypeWeb:     "PC Web",
				nums.ClientTypeMobile:  "移动 Web",
				nums.ClientTypeAndroid: "Android",
				nums.ClientTypeIOS:     "iOS",
			}),
			"applyLimit": enumLabels(map[nums.ApplyLimitType]string{
				nums.ApplyLimitTypeUdid: "同设备号不限次数",
				nums.ApplyLimitTypeIP:   "同设备 IP 限一次",
			}),
			"claimLimit": enumLabels(map[nums.ClaimLimitType]string{
				nums.ClaimLimitTypeDeposit:  "充值后才可领取",
				nums.ClaimLimitTypeBank:     "绑卡后才可领取",
				nums.ClaimLimitTypeSms:      "短信后才可领取",
				nums.ClaimLimitTypeEmail:    "邮箱后才可领取",
				nums.ClaimLimitTypeRealname: "实名后才可领取",
			}),
			"bonus_mode": enumLabels(map[nums.BonusMode]string{
				nums.BonusModeUnspecified:  "未指定",
				nums.BonusFixed:            "固定多档",
				nums.BonusPercentage:       "比例多档",
				nums.BonusFixedTiered:      "固定阶梯最高",
				nums.BonusPercentageTiered: "比例阶梯最高",
				nums.BonusSeparate:         "单独奖励",
			}),
			"bet_claim_mode": enumLabels(map[nums.BetClaimMode]string{
				nums.BetClaimModeNone:         "未指定",
				nums.BetClaimModeByItem:       "逐条",
				nums.BetClaimModeByHighest:    "最高档",
				nums.BetClaimModeByCumulative: "累计",
			}),
			"deposit_reward_type": enumLabels(map[nums.DepositRewardType]string{
				nums.DepositRewardTypeUnspecified: "未指定",
				nums.DepositFirst:                 "首充",
				nums.DepositSecond:                "次存",
				nums.DepositCumulative:            "累计",
				nums.DepositSingle:                "单笔",
			}),
			"wheel_trigger_mode": enumLabels(map[nums.WheelTriggerMode]string{
				nums.WheelTriggerBet:                            "仅投注",
				nums.WheelTriggerDeposit:                        "仅充值",
				nums.WheelTriggerBet | nums.WheelTriggerDeposit: "投注或充值",
			}),
		},
	},
	audit.TargetActivityOrder: {label: "活动订单"},
}

// describeActivityOperation 根据活动操作和快照生成变更描述。
func describeActivityOperation(event Event, actor string) string {
	before, after := decodeSnapshot(event.BeforeSnapshot), decodeSnapshot(event.AfterSnapshot)
	target := describeTarget(*event.Target)
	switch event.ActionKey {
	case "activity.create":
		if name, _ := after["name"].(string); name != "" {
			return fmt.Sprintf("%s 创建了%s，名称为%s。", actor, target, name)
		}
		return fmt.Sprintf("%s 创建了%s。", actor, target)
	case "activity.order.claim", "activity.order.audit":
		return describeActivityOrder(event.ActionKey, actor, target, after)
	case "activity.checkin":
		round, roundOK := snapshotNumber(after["cycleRound"])
		day, dayOK := snapshotNumber(after["dayOfCycle"])
		if roundOK && dayOK {
			return fmt.Sprintf("%s 为%s 完成了第 %d 周期第 %d 天的签到。", actor, target, round, day)
		}
	case "activity.close", "activity.publish":
		verb := "关闭"
		if event.ActionKey == "activity.publish" {
			verb = "发布"
		}
		oldStatus, oldOK := snapshotNumber(before["status"])
		newStatus, newOK := snapshotNumber(after["status"])
		if oldOK && newOK && oldStatus != newStatus {
			return fmt.Sprintf("%s %s了%s，状态由%s变为%s。", actor, verb, target,
				snapshotValue(before, audit.TargetActivity, "status"), snapshotValue(after, audit.TargetActivity, "status"))
		}
	case "activity.update":
		return describeUpdatedFields(event, actor, target, true) + describeSettingsChanges(event, actor, target)
	case "activity.auto-audit.update":
		return describeUpdatedFields(event, actor, target, true)
	}
	return ""
}
