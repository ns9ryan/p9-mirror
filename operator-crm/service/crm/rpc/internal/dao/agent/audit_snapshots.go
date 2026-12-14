package agent

import (
	"context"

	"oa.98ent.com/p9/common/audit"
)

type AuditSnapshots = audit.Snapshots

type auditSnapshotsKey struct{}

// WithAuditSnapshots 将本次 RPC 的快照接收器传给 DAO。
func WithAuditSnapshots(ctx context.Context, snapshots *AuditSnapshots) context.Context {
	return context.WithValue(ctx, auditSnapshotsKey{}, snapshots)
}

func captureAuditAccount(ctx context.Context, account string) {
	if snapshots, _ := ctx.Value(auditSnapshotsKey{}).(*AuditSnapshots); snapshots != nil {
		snapshots.TargetID = account
	}
}

func captureAuditField(ctx context.Context, field string, before, after any) {
	if snapshots, _ := ctx.Value(auditSnapshotsKey{}).(*AuditSnapshots); snapshots != nil {
		snapshots.Before = map[string]any{field: before}
		snapshots.After = map[string]any{field: after}
	}
}

// agentStatusSnapshot 保留状态原值，并提供查询展示所需的中文文案。
func agentStatusSnapshot(status int64) map[string]any {
	snapshot := map[string]any{"status": status}
	var label string
	switch status {
	case statusNormal:
		label = "正常"
	case statusFrozen:
		label = "冻结"
	case statusDisabled:
		label = "禁用"
	}
	if label != "" {
		snapshot["_display"] = map[string]string{"status": label}
	}
	return snapshot
}

// captureProfileAudit 仅保留昵称、头像的值，其余资料只记录变更字段名。
func captureProfileAudit(ctx context.Context, before, after []string) {
	snapshots, _ := ctx.Value(auditSnapshotsKey{}).(*AuditSnapshots)
	if snapshots == nil {
		return
	}

	beforeFields := make(map[string]any)
	afterFields := make(map[string]any)
	var changedFields []string
	fields := [...]string{
		"avatarUrl", "realName", "telegram", "facebook", "whatsapp", "mobile",
		"nickname", "idDocumentNo", "zalo", "twitter", "line", "email",
	}
	for index, field := range fields {
		if before[index] == after[index] {
			continue
		}
		switch field {
		case "avatarUrl", "nickname":
			beforeFields[field] = before[index]
			afterFields[field] = after[index]
		default:
			changedFields = append(changedFields, field)
		}
	}
	if len(changedFields) > 0 {
		afterFields["changedFields"] = changedFields
	}
	snapshots.Before, snapshots.After = beforeFields, afterFields
}
