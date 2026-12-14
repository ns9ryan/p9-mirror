package agentservicelogic

import (
	"strconv"

	"oa.98ent.com/p9/common/audit"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/pb/crmrpc/agentpb"
)

// createdAgentAudit 使用实际创建结果构造快照。
func createdAgentAudit(resp *agentpb.AddAgentResp) audit.Operation {
	var operation audit.Operation
	if account := resp.GetAccount(); account != "" {
		operation.TargetType, operation.TargetID = audit.TargetAgent, account
	}
	if resp != nil {
		operation.After = map[string]any{
			"agentId":   strconv.FormatInt(resp.GetId(), 10),
			"agentCode": resp.GetCode(),
			"parentId":  strconv.FormatInt(resp.GetParentId(), 10),
			"shareRate": resp.GetShareRate(),
		}
	}
	return operation
}

// agentApplicationSnapshot 明确选取审计字段，避免序列化整个申请或审批响应。
func agentApplicationSnapshot(item *agentpb.AgentApplyItem) map[string]any {
	fields := map[string]any{
		"applicationId":  strconv.FormatInt(item.GetId(), 10),
		"auditStatus":    item.GetAuditStatus(),
		"applyShareRate": item.GetApplyShareRate(),
	}
	if item.GetAgentId() > 0 {
		fields["agentId"] = strconv.FormatInt(item.GetAgentId(), 10)
	}
	return fields
}
