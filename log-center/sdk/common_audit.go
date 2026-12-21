package sdk

import (
	"context"

	"oa.98ent.com/p9/common/audit"
)

var _ audit.Reporter = (*Client)(nil)

func (c *Client) ReportLogin(ctx context.Context, event audit.Event, login audit.Login) error {
	return c.Login().ReportLogin(withAuditEvent(ctx, event), event.Description, LoginReport{
		CatalogID: event.CatalogID, ActionKey: event.ActionKey, Outcome: auditOutcome(event.Outcome),
		Account: login.Account, SubjectType: login.SubjectType, LoginType: login.LoginType, FailReason: login.FailReason,
		ActorID: login.ActorID, ActorAccount: login.ActorAccount, ActorType: login.ActorType,
	})
}

func (c *Client) ReportOperation(ctx context.Context, event audit.Event, operation audit.Operation) error {
	return c.Operation().ReportOp(withAuditEvent(ctx, event), event.Description, OpReport{
		CatalogID: event.CatalogID, ActionKey: event.ActionKey, Outcome: auditOutcome(event.Outcome),
		TargetType: operation.TargetType, TargetID: operation.TargetID, FailReason: operation.FailReason, Before: operation.Before, After: operation.After,
	})
}

func (c *Client) ReportBehavior(ctx context.Context, event audit.Event, behavior audit.Behavior) error {
	return c.Behavior().ReportBehavior(withAuditEvent(ctx, event), event.Description, BehaviorReport{
		CatalogID: event.CatalogID, ActionKey: event.ActionKey, Outcome: auditOutcome(event.Outcome), Ext: behavior.Ext,
	})
}

func withAuditEvent(ctx context.Context, event audit.Event) context.Context {
	if event.StartedAt.IsZero() {
		return ctx
	}
	fields, _ := ctx.Value(eventContextKey{}).(EventContext)
	fields.StartedAt = event.StartedAt
	return WithEventContext(ctx, fields)
}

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
