package user

import (
	"context"

	"oa.98ent.com/p9/common/audit"
	"oa.98ent.com/p9/core/rpc/service"
)

func userAuditTarget(ctx context.Context, deps *service.Deps, id int64, businessErr error) audit.Operation {
	operation := audit.Resource(audit.TargetAdminUser, id)
	if businessErr == nil && id > 0 {
		if user, err := deps.ActiveUserByID(ctx, id); err == nil {
			operation.After = map[string]any{"username": user.Username}
		}
	}
	return operation
}
