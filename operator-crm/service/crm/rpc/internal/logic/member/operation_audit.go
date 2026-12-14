package memberlogic

import "oa.98ent.com/p9/common/audit"

func memberAuditTarget(memberCode string) audit.Operation {
	if memberCode == "" {
		return audit.Operation{}
	}
	return audit.Operation{TargetType: audit.TargetMember, TargetID: memberCode}
}
