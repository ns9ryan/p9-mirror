// 本文件负责登录、操作和行为的 SDK 上报入口。
package sdk

import (
	"context"
	"errors"
	"net/netip"
	"strings"
	"time"
	"unicode/utf8"

	"go.opentelemetry.io/otel/trace"

	"oa.98ent.com/p9/common/ctxdata"
)

// EventContext provides request details unavailable in the legacy identity extractor.
// SessionID is an audit correlation identifier. Supply it from trusted session metadata.
type EventContext struct {
	Identity
	ActorAccount, ActorType, UserAgent, UDID, SessionID string
	StartedAt                                           time.Time
}

type eventContextKey struct{}

// WithEventContext 将本次上报所需的设备、请求和审计上下文字段写入上下文。
func WithEventContext(ctx context.Context, fields EventContext) context.Context {
	return context.WithValue(ctx, eventContextKey{}, fields)
}

type LoginSDK struct{ client *Client }
type OperationSDK struct{ client *Client }
type BehaviorSDK struct{ client *Client }

// Login 返回登录审计入口。
func (c *Client) Login() LoginSDK { return LoginSDK{c} }

// Operation 返回业务操作审计入口。
func (c *Client) Operation() OperationSDK { return OperationSDK{c} }

// Behavior 返回行为审计入口。
func (c *Client) Behavior() BehaviorSDK { return BehaviorSDK{c} }

type LoginReport struct {
	CatalogID   int64   `json:"-"`
	ActionKey   string  `json:"-"`
	Account     string  `json:"account"`
	SubjectType string  `json:"subjectType"`
	LoginType   int32   `json:"loginType"`
	Outcome     Outcome `json:"-"`
	FailReason  string  `json:"failReason,omitempty"`

	// Actor fields describe the operator. Account and SubjectType describe the login subject.
	ActorID      string `json:"-"`
	ActorAccount string `json:"-"`
	ActorType    string `json:"-"`
}

type OpReport struct {
	CatalogID            int64
	ActionKey            string
	TargetType, TargetID string
	FailReason           string
	Before, After        any
	Outcome              Outcome
}

type BehaviorReport struct {
	CatalogID int64
	ActionKey string
	Ext       map[string]any
	Outcome   Outcome
}

// ReportLogin 提交登录结果、登录账号和操作人信息。
func (s LoginSDK) ReportLogin(ctx context.Context, apiDesc string, req LoginReport) error {
	switch req.SubjectType {
	case "admin", "agent", "member":
	default:
		return errors.New("invalid login subject type")
	}
	return s.client.reportScenario(ctx, apiDesc, Result{EventType: "LOGIN", catalogID: req.CatalogID, catalogAction: req.ActionKey, Outcome: req.Outcome, login: &req})
}

// ReportOp 提交操作审计及其目标和前后快照。
func (s OperationSDK) ReportOp(ctx context.Context, apiDesc string, req OpReport) error {
	return s.client.reportScenario(ctx, apiDesc, Result{EventType: "OPERATION", catalogID: req.CatalogID, catalogAction: req.ActionKey, Outcome: req.Outcome,
		Target: Target{Type: req.TargetType, ID: req.TargetID}, failReason: req.FailReason, BeforeSnapshot: req.Before, AfterSnapshot: req.After})
}

// ReportBehavior 提交客户端行为审计信息。
func (s BehaviorSDK) ReportBehavior(ctx context.Context, apiDesc string, req BehaviorReport) error {
	if req.Outcome == 0 {
		req.Outcome = Success
	}
	return s.client.reportScenario(ctx, apiDesc, Result{EventType: "BEHAVIOR", catalogID: req.CatalogID, catalogAction: req.ActionKey, Outcome: req.Outcome, behavior: req.Ext})
}

// reportScenario 合并可信身份及业务字段并提交审计场景事件。
func (c *Client) reportScenario(ctx context.Context, desc string, result Result) error {
	if c == nil {
		return errors.New("audit SDK requires a client")
	}
	if result.catalogID < 0 || (result.catalogID == 0 && result.catalogAction == "") ||
		(result.catalogAction != "" && !identifier.MatchString(result.catalogAction)) {
		return errors.New("invalid audit catalog reference")
	}
	if !utf8.ValidString(desc) || utf8.RuneCountInString(desc) > 255 || strings.ContainsRune(desc, 0) {
		return errors.New("invalid audit description")
	}
	fields, _ := ctx.Value(eventContextKey{}).(EventContext)
	var identity Identity
	if fields.UserAgent == "" {
		fields.UserAgent = ctxdata.UserAgentFromCtx(ctx)
	}
	if fields.UDID == "" {
		fields.UDID = ctxdata.UdidFromCtx(ctx)
	}
	if fields.IP == "" {
		fields.IP = ctxdata.ClientIPFromCtx(ctx)
	}
	if claims := ctxdata.ClaimsFromCtx(ctx); claims != nil {
		identity = claimsIdentity(claims)
		fields.ActorAccount = claims.Username
		fields.ActorType = string(claims.UserType)
	} else {
		var err error
		identity, err = c.identity(ctx)
		canUseRealm := result.EventType == "LOGIN" || (result.EventType == "OPERATION" && fields.ActorID == "")
		if canUseRealm && identity.ActorID == "" && fields.Realm != "" {
			fields.ActorAccount, fields.ActorType = "", ""
			identity = Identity{Realm: fields.Realm, SiteCode: fields.SiteCode, IP: fields.IP}
		} else if err != nil {
			return err
		}
	}
	if login := result.login; login != nil && (login.ActorID != "" || login.ActorAccount != "" || login.ActorType != "") {
		for _, value := range []string{login.ActorID, login.ActorAccount, login.ActorType} {
			if !utf8.ValidString(value) || strings.ContainsRune(value, 0) {
				return errors.New("invalid login actor")
			}
		}
		identity.ActorID = login.ActorID
		fields.ActorAccount, fields.ActorType = login.ActorAccount, login.ActorType
	}
	if fields.IP != "" {
		identity.IP = fields.IP
	}
	if (identity.Realm != Platform && identity.Realm != Operator && identity.Realm != Agent && identity.Realm != Member) ||
		(identity.Realm == Platform && identity.SiteCode != "") ||
		(identity.Realm != Platform && !identifier.MatchString(identity.SiteCode)) ||
		len(identity.ActorID) > 128 || (result.EventType == "BEHAVIOR" && identity.ActorID == "") ||
		len(fields.SessionID) > 128 {
		return errors.New("invalid audit identity")
	}
	if identity.IP != "" {
		ip, err := netip.ParseAddr(identity.IP)
		if err != nil || ip.Zone() != "" {
			return errors.New("invalid audit client IP")
		}
		identity.IP = ip.Unmap().String()
	}
	started := fields.StartedAt
	now := time.Now()
	if started.IsZero() {
		started = now
	}
	if started.UnixMilli() <= 0 || started.After(now) {
		return errors.New("invalid audit start time")
	}
	traceID := trace.SpanContextFromContext(ctx).TraceID()
	op := Operation{client: c, identity: identity, started: started, request: &fields}
	if traceID.IsValid() {
		op.traceID = traceID.String()
	}
	result.description = desc
	pending, err := op.Prepare(ctx, result)
	if err != nil {
		return err
	}
	receipt, err := pending.Send(ctx)
	if err == nil && !receipt.Accepted {
		return errors.New("audit event was not accepted")
	}
	return err
}

type eventMetadata struct {
	ActorAccount string `json:"actorAccount,omitempty"`
	ActorType    string `json:"actorType,omitempty"`
	ClientIP     string `json:"clientIp,omitempty"`
	UserAgent    string `json:"userAgent,omitempty"`
	UDID         string `json:"udid,omitempty"`
	SessionID    string `json:"sessionId,omitempty"`
}

// metadata 提取业务上报请求中随事件保存的元数据。
func (o *Operation) metadata() *eventMetadata {
	if o.request == nil {
		return nil
	}
	return &eventMetadata{ActorAccount: o.request.ActorAccount, ActorType: o.request.ActorType,
		ClientIP: o.identity.IP, UserAgent: o.request.UserAgent, UDID: o.request.UDID, SessionID: o.request.SessionID}
}
