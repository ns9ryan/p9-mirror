package member

const (
	MemberStatusNormal   int64 = 1
	MemberStatusFrozen   int64 = 2
	MemberStatusDisabled int64 = 3
)

// MemberStatusLabel returns the display label for a known member status.
func MemberStatusLabel(status int64) (string, bool) {
	switch status {
	case MemberStatusNormal:
		return "正常", true
	case MemberStatusFrozen:
		return "冻结", true
	case MemberStatusDisabled:
		return "禁用", true
	default:
		return "", false
	}
}
