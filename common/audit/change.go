package audit

import (
	"context"
	"strconv"
	"time"

	"github.com/zeromicro/go-zero/core/logx"
)

// Resource builds a target for a numeric resource ID when one is available.
func Resource(targetType string, id int64) Operation {
	if id <= 0 {
		return Operation{}
	}
	return Operation{TargetType: targetType, TargetID: strconv.FormatInt(id, 10)}
}

// ChangeResource records a change to a resource whose ID is known at entry.
func ChangeResource(ctx context.Context, reporter Reporter, actionKey string, businessErr *error, targetType string, id int64) func() {
	return Change(ctx, reporter, actionKey, businessErr, func(error) Operation {
		return Resource(targetType, id)
	})
}

// Target types describe the affected resource. Services can define additional types.
const (
	TargetAgent              = "agent"
	TargetMember             = "member"
	TargetMenu               = "menu"
	TargetAPI                = "api"
	TargetRole               = "role"
	TargetAdminUser          = "admin_user"
	TargetAgentApplication   = "agent_application"
	TargetAgentConfig        = "agent_config"
	TargetAgentLevel         = "agent_level"
	TargetMemberAutoLevel    = "member_auto_level"
	TargetMemberFixedLevel   = "member_fixed_level"
	TargetMemberVIPConfig    = "member_vip_config"
	TargetMemberVIPLevel     = "member_vip_level"
	TargetMemberVIPIconGroup = "member_vip_icon_group"
	TargetActivity            = "activity"
	TargetActivityOrder       = "activity_order"
	TargetTaskConfig          = "task_config"
	TargetTaskReward          = "task_reward"
	TargetTaskGlobalConfig    = "task_global_config"
	TargetMemberDepositOrder  = "member_deposit_order"
)

// Change captures the start time and returns a function to defer.
// businessErr should point to the caller's named error result.
// operation builds the audit payload after the business operation returns.
func Change(ctx context.Context, reporter Reporter, actionKey string, businessErr *error, operation func(error) Operation) func() {
	if reporter == nil {
		return func() {}
	}
	event := Event{ActionKey: actionKey, StartedAt: time.Now()}
	return func() {
		result := *businessErr
		if err := ReportOperationResult(ctx, reporter, event, operation(result), result); err != nil {
			logx.WithContext(ctx).Errorf("audit change report failed for %s: %v", actionKey, err)
		}
	}
}

// Snapshots contains the target and the fields selected for an operation audit.
type Snapshots struct {
	TargetID string
	Before   map[string]any
	After    map[string]any
}

// Operation builds the audit payload and includes snapshots for successful changes.
func (snapshots *Snapshots) Operation(targetType string, businessErr error) Operation {
	var operation Operation
	if snapshots.TargetID != "" {
		operation.TargetType, operation.TargetID = targetType, snapshots.TargetID
	}
	if businessErr == nil {
		if len(snapshots.Before) > 0 {
			operation.Before = snapshots.Before
		}
		if len(snapshots.After) > 0 {
			operation.After = snapshots.After
		}
	}
	return operation
}
