package query

import (
	"encoding/json"
	"fmt"
)

var activityDescriptionResources = map[string]descriptionResource{
	"activity": {
		label: "活动",
		fieldLabels: map[string]string{
			"name": "名称", "type": "活动类型", "status": "状态", "applyMode": "参与模式",
			"cycleMode": "循环模式", "section": "活动所属", "isPermanent": "永久活动",
			"openAt": "开始时间", "closeAt": "结束时间", "releaseAt": "发布时间",
			"autoAudit": "自动审核", "autoAuditMaxAmt": "自动审核金额上限",
			"wageringMultiplier": "洗码倍数", "wageringBase": "洗码计算基数",
			"payoutMode": "奖励派发模式", "payoutTiming": "奖励派发时间", "claimExpireSec": "领取有效期（秒）",
			"allowedClients": "允许参与的客户端", "allowedFixedLevel": "允许参与的固定层级",
			"allowedAutoLevel": "允许参与的自动层级", "allowedGameIds": "允许参与的游戏",
			"allowedAgentIds": "允许参与的代理", "applyLimit": "参与限制", "claimLimit": "领取限制",
			"showInList": "在活动列表展示", "showInSidebar": "在侧边栏展示", "sortWeight": "排序权重",
		},
		numberLabels: map[string]map[json.Number]string{
			"type": {
				"1": "充值", "2": "洗码", "3": "推荐会员", "4": "幸运转盘", "5": "助力", "6": "盲盒", "7": "新人彩金",
				"8": "全民代理", "9": "救援金", "10": "幸运注单", "11": "VIP奖金", "12": "红包雨", "13": "图文（广告）", "14": "签到",
			},
			"status":              {"1": "草稿", "2": "进行中", "3": "已结束"},
			"applyMode":           {"1": "自动参与", "2": "手动参与"},
			"section":             {"1": "大厅", "2": "电子", "3": "体育"},
			"cycleMode":           {"0": "未指定", "1": "不循环", "2": "每日", "3": "每周", "4": "每月", "5": "无限"},
			"payoutMode":          {"1": "手动领取过期作废", "2": "手动领取过期自动领", "3": "自动派发"},
			"payoutTiming":        {"1": "实时", "2": "次日"},
			"wageringBase":        {"0": "未指定", "1": "本金+赠送", "2": "仅赠送"},
			"allowedClients":      {"1": "PC Web", "2": "移动 Web", "3": "Android", "4": "iOS"},
			"applyLimit":          {"1": "同设备号不限次数", "2": "同设备 IP 限一次"},
			"claimLimit":          {"1": "充值后才可领取", "2": "绑卡后才可领取", "3": "短信后才可领取", "4": "邮箱后才可领取", "5": "实名后才可领取"},
			"bonus_mode":          {"0": "未指定", "1": "固定多档", "2": "比例多档", "3": "固定阶梯最高", "4": "比例阶梯最高", "5": "单独奖励"},
			"bet_claim_mode":      {"0": "未指定", "1": "逐条", "2": "最高档", "3": "累计"},
			"deposit_reward_type": {"0": "未指定", "1": "首充", "2": "次存", "3": "累计", "4": "单笔"},
			"wheel_trigger_mode":  {"1": "仅投注", "2": "仅充值", "3": "投注或充值"},
		},
	},
	"activity_order": {label: "活动订单"},
	"task_config": {
		label: "任务配置",
		fieldLabels: map[string]string{
			"status": "状态", "completionAmount": "完成条件金额", "rewardAmount": "奖励金额",
			"payoutMode": "派发方式", "sort": "排序",
		},
		numberLabels: map[string]map[json.Number]string{"status": {"1": "启用", "2": "禁用"}},
	},
	"task_reward": {
		label:       "任务奖励订单",
		fieldLabels: map[string]string{"status": "状态"},
		numberLabels: map[string]map[json.Number]string{
			"status": {"1": "待领取", "2": "待派发"},
		},
	},
	"task_global_config": {
		label: "任务全局配置",
		fieldLabels: map[string]string{
			"autoLevelIds": "自动层级", "fixedLevelIds": "固定层级",
			"turnoverMultiple": "洗码倍数", "clientTypes": "客户端类型",
			"limitDevice": "同设备领取限制", "effectTime": "生效时间", "status": "开关",
		},
	},
}

func describeActivityOperation(event Event, actor string) string {
	before, after := decodeSnapshot(event.BeforeSnapshot), decodeSnapshot(event.AfterSnapshot)
	target := describeTarget(*event.Target)
	switch event.ActionKey {
	case "activity.create":
		if name, _ := after["name"].(string); name != "" {
			return fmt.Sprintf("%s 创建了%s，名称为%s。", actor, target, name)
		}
		return fmt.Sprintf("%s 创建了%s。", actor, target)
	case "activity.order.claim":
		var member, activity string
		if code, _ := after["memberCode"].(string); code != "" {
			member = "为会员-" + code + " "
		}
		if id, ok := snapshotNumber(after["activityId"]); ok && id > 0 {
			activity = fmt.Sprintf("活动-%d", id)
		}
		if name, _ := after["activityName"].(string); name != "" {
			if activity == "" {
				activity = "活动「" + name + "」"
			} else {
				activity += "（" + name + "）"
			}
		}
		if activity != "" {
			return fmt.Sprintf("%s %s提交了%s 的奖励领取请求，所属活动为%s。", actor, member, target, activity)
		}
		return fmt.Sprintf("%s %s提交了%s 的奖励领取请求。", actor, member, target)
	case "activity.order.audit":
		switch action, _ := snapshotNumber(after["action"]); action {
		case 1:
			return fmt.Sprintf("%s 审核通过了%s。", actor, target)
		case 2:
			return fmt.Sprintf("%s 拒绝了%s的审核申请。", actor, target)
		}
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
				snapshotValue(before, "activity", "status"), snapshotValue(after, "activity", "status"))
		}
	case "task.reward.status.update":
		if orderNo, _ := after["orderNo"].(string); orderNo != "" {
			target = resourceLabel("task_reward") + "-" + orderNo
		}
		return describeUpdatedFields(event, actor, target, true)
	case "task.global-config.update":
		target = "站点-" + event.Target.ID + " 的任务全局配置"
		fallthrough
	case "task.config.update", "activity.update":
		return describeUpdatedFields(event, actor, target, true) + describeSettingsChanges(event, actor, target)
	case "activity.auto-audit.update":
		return describeUpdatedFields(event, actor, target, true)
	}
	return ""
}
