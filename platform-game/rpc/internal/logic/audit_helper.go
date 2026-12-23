package logic

import (
	"oa.98ent.com/p9/common/audit"
)

// GameOperationSnapshot 游戏操作快照，用于审计日志
type GameOperationSnapshot struct {
	TargetID string
	Before   map[string]any
	After    map[string]any
}

// Operation 转换为审计 Operation
func (s *GameOperationSnapshot) Operation(targetType string, err error) audit.Operation {
	op := audit.Operation{
		TargetType: targetType,
		TargetID:   s.TargetID,
		Before:     s.Before,
		After:      s.After,
	}
	if err != nil {
		op.FailReason = err.Error()
	}
	return op
}
