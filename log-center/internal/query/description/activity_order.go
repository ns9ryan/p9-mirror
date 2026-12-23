// 本文件负责活动奖励订单领取和审核的文案。
package description

import (
	"fmt"

	"oa.98ent.com/p9/log-center/internal/nums"
)

// describeActivityOrder 根据操作和后快照描述活动奖励订单。
func describeActivityOrder(actionKey, actor, target string, after map[string]any) string {
	switch actionKey {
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
		switch action, _ := snapshotNumber(after["action"]); nums.ActivityOrderAuditAction(action) {
		case nums.ActivityOrderAuditApprove:
			return fmt.Sprintf("%s 审核通过了%s。", actor, target)
		case nums.ActivityOrderAuditReject:
			return fmt.Sprintf("%s 拒绝了%s的审核申请。", actor, target)
		}
	}
	return ""
}
