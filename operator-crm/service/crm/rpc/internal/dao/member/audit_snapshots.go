package member

import (
	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/sql"

	"oa.98ent.com/p9/common/audit"
	"oa.98ent.com/p9/operator-crm/ent"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/pb/crmrpc/memberpb"
)

type AuditSnapshots = audit.Snapshots

func auditFieldChange(field string, before, after any) AuditSnapshots {
	return AuditSnapshots{
		Before: map[string]any{field: before},
		After:  map[string]any{field: after},
	}
}

// Store only the field name for changes whose values are private.
func recordPrivateChange(s *AuditSnapshots, field string) {
	if s.After == nil {
		s.After = make(map[string]any)
	}
	fields, _ := s.After["_changedFields"].([]string)
	s.After["_changedFields"] = append(fields, field)
}

func lockAuditSnapshot(selector *sql.Selector) {
	if selector.Dialect() == dialect.Postgres {
		selector.ForUpdate()
	}
}

func statusSnapshot(status int64) map[string]any {
	snapshot := map[string]any{"status": status}
	if label, ok := MemberStatusLabel(status); ok {
		snapshot["_display"] = map[string]string{"status": label}
	}
	return snapshot
}

func profileAuditSnapshots(before, after *ent.MemberProfile, request *memberpb.UpdateMemberContactRequest) AuditSnapshots {
	snapshots := AuditSnapshots{Before: make(map[string]any), After: make(map[string]any)}
	if request.Nickname != nil {
		snapshots.Before["nickname"] = before.Nickname
		snapshots.After["nickname"] = after.Nickname
	}
	if request.AvatarId != nil {
		snapshots.Before["avatarId"] = before.AvatarID
		snapshots.After["avatarId"] = after.AvatarID
	}
	if request.AvatarFrameId != nil {
		snapshots.Before["avatarFrameId"] = before.AvatarFrameID
		snapshots.After["avatarFrameId"] = after.AvatarFrameID
	}
	return snapshots
}
