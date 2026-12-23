// 本文件负责通用业务审计接口与 Log Center SDK 的适配。
package sdk

import (
	"context"

	"oa.98ent.com/p9/common/audit"
)

var _ audit.Reporter = (*Client)(nil)

// ReportLogin 提交登录结果、登录账号和操作人信息。
func (c *Client) ReportLogin(ctx context.Context, event audit.Event, login audit.Login) error {
	return c.Login().ReportLogin(withAuditEvent(ctx, event), event.Description, LoginReport{
		CatalogID: event.CatalogID, ActionKey: event.ActionKey, Outcome: auditOutcome(event.Outcome),
		Account: login.Account, SubjectType: login.SubjectType, LoginType: login.LoginType, FailReason: login.FailReason,
		ActorID: login.ActorID, ActorAccount: login.ActorAccount, ActorType: login.ActorType,
	})
}

// ReportOperation 提交操作结果和目标、快照等审计信息。
func (c *Client) ReportOperation(ctx context.Context, event audit.Event, operation audit.Operation) error {
	return c.Operation().ReportOp(withAuditEvent(ctx, event), event.Description, OpReport{
		CatalogID: event.CatalogID, ActionKey: event.ActionKey, Outcome: auditOutcome(event.Outcome),
		TargetType: operation.TargetType, TargetID: operation.TargetID, FailReason: operation.FailReason, Before: operation.Before, After: operation.After,
	})
}

// ReportBehavior 提交客户端行为审计信息。
func (c *Client) ReportBehavior(ctx context.Context, event audit.Event, behavior audit.Behavior) error {
	return c.Behavior().ReportBehavior(withAuditEvent(ctx, event), event.Description, BehaviorReport{
		CatalogID: event.CatalogID, ActionKey: event.ActionKey, Outcome: auditOutcome(event.Outcome), Ext: behavior.Ext,
	})
}

// withAuditEvent 把通用审计事件的开始时间传给 SDK。
func withAuditEvent(ctx context.Context, event audit.Event) context.Context {
	if event.StartedAt.IsZero() {
		return ctx
	}
	fields, _ := ctx.Value(eventContextKey{}).(EventContext)
	fields.StartedAt = event.StartedAt
	return WithEventContext(ctx, fields)
}

// auditOutcome 将通用审计结果映射为 SDK 使用的枚举。
func auditOutcome(outcome audit.Outcome) Outcome {
	switch outcome {
	case audit.Success:
		return Success
	case audit.Failed:
		return Failed
	case audit.Unknown:
		return Unknown
	default:
		return 0
	}
}
