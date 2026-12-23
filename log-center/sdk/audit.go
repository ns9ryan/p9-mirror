// 本文件负责审计 SDK 的身份、请求准备及发送。
// Package sdk reports audit events from business services.
package sdk

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"regexp"
	"strconv"
	"time"

	"oa.98ent.com/p9/common/ctxdata"
	pb "oa.98ent.com/p9/log-center/rpc/types/logcenter"

	"go.opentelemetry.io/otel/trace"
	"google.golang.org/grpc/metadata"
	"google.golang.org/protobuf/proto"
)

type Realm string

const (
	Platform Realm = "PLATFORM"
	Operator Realm = "OPERATOR"
	Agent    Realm = "AGENT"
	Member   Realm = "MEMBER"
)

type Outcome = pb.Outcome

const (
	Success Outcome = pb.Outcome_SUCCESS
	Failed  Outcome = pb.Outcome_FAILED
	Unknown Outcome = pb.Outcome_UNKNOWN
)

type Identity struct {
	Realm    Realm
	ActorID  string
	SiteCode string
	IP       string
}

type identityKey struct{}

var identifier = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:-]{0,127}$`)

// WithIdentity 将可信认证中间件确认的身份写入审计上下文。
func WithIdentity(ctx context.Context, identity Identity) context.Context {
	return context.WithValue(ctx, identityKey{}, identity)
}

type IdentityExtractor func(context.Context) (Identity, error)

type Client struct {
	rpc      pb.LogCenterClient
	source   string
	identity IdentityExtractor
}

// New 创建审计 SDK 客户端并设置身份提取器。
func New(rpc pb.LogCenterClient, source string, extractor IdentityExtractor) (*Client, error) {
	if rpc == nil || source == "" {
		return nil, errors.New("audit SDK requires RPC client and source")
	}
	if extractor == nil {
		extractor = func(ctx context.Context) (Identity, error) {
			identity, ok := ctx.Value(identityKey{}).(Identity)
			if !ok {
				claims := ctxdata.ClaimsFromCtx(ctx)
				if claims == nil {
					return Identity{}, errors.New("missing authenticated audit identity")
				}
				identity = claimsIdentity(claims)
			}
			return identity, nil
		}
	}
	return &Client{rpc: rpc, source: source, identity: extractor}, nil
}

// claimsIdentity 从可信登录凭证提取操作人、站点和审计范围。
func claimsIdentity(claims *ctxdata.Claims) Identity {
	identity := Identity{Realm: Operator, SiteCode: claims.OperatorCode, IP: claims.ClientIP}
	if claims.UserID > 0 {
		identity.ActorID = strconv.FormatInt(claims.UserID, 10)
	}
	switch {
	case claims.UserType == ctxdata.UserTypeAgent:
		identity.Realm = Agent
	case claims.UserType.IsPlatform() || claims.IsPlatform:
		identity.Realm, identity.SiteCode = Platform, ""
	case claims.UserType == "member":
		identity.Realm = Member
	}
	return identity
}

type Target struct {
	Type string `json:"type"`
	ID   string `json:"id"`
}

type Operation struct {
	client   *Client
	identity Identity
	started  time.Time
	request  *EventContext
	traceID  string
}

// Begin 以当前时间开始一次审计操作。
func (c *Client) Begin(ctx context.Context) (*Operation, error) {
	return c.BeginAt(ctx, time.Now())
}

// BeginAt 从请求上下文取得可信操作人和链路标识，使用传入的业务开始时间计算耗时。
func (c *Client) BeginAt(ctx context.Context, started time.Time) (*Operation, error) {
	identity, err := c.identity(ctx)
	if err != nil {
		return nil, err
	}
	if identity.ActorID == "" || len(identity.ActorID) > 128 ||
		(identity.SiteCode != "" && !identifier.MatchString(identity.SiteCode)) ||
		(identity.Realm != Platform && identity.Realm != Operator && identity.Realm != Agent) ||
		(identity.Realm != Platform && identity.SiteCode == "") {
		return nil, errors.New("invalid audit identity")
	}
	if identity.IP != "" {
		ip, err := netip.ParseAddr(identity.IP)
		if err != nil || ip.Zone() != "" {
			return nil, errors.New("invalid audit client IP")
		}
		identity.IP = ip.Unmap().String()
	}
	id := trace.SpanContextFromContext(ctx).TraceID()
	var traceID string
	if id.IsValid() {
		traceID = id.String()
	}
	return &Operation{client: c, identity: identity, started: started, traceID: traceID}, nil
}

type Result struct {
	EventType      string
	MenuCode       string
	ModuleCode     string
	ActionKey      string
	Target         Target
	BeforeSnapshot any
	AfterSnapshot  any
	Outcome        Outcome
	description    string
	catalogID      int64
	catalogAction  string
	failReason     string
	login          *LoginReport
	behavior       map[string]any
}

type auditFields struct {
	MenuCode   string `json:"menuCode,omitempty"`
	ModuleCode string `json:"moduleCode,omitempty"`
	Realm      Realm  `json:"realm"`
	ActorID    string `json:"actorId,omitempty"`
	IP         string `json:"ip,omitempty"`
	ActionKey  string `json:"actionKey,omitempty"`
	Target     Target `json:"target,omitzero"`
	DurationMS int64  `json:"durationMs"`
	FailReason string `json:"failReason,omitempty"`
}

type Pending struct {
	client  *Client
	request *pb.ReportEventRequest
}

// EventID 返回预分配的事件 ID，提交尚未确认时也可以读取。
func (p *Pending) EventID() int64 {
	return p.request.GetReservation().GetEventId()
}

// MarshalBinary 序列化待发送请求，以便进程重启后按原凭证重试。
// 序列化数据包含审计快照，需按审计数据的访问权限保管。
func (p *Pending) MarshalBinary() ([]byte, error) {
	return proto.Marshal(p.request)
}

// Restore 从已保存的数据恢复待发送请求，并校验其来源与当前客户端一致。
func (c *Client) Restore(data []byte) (*Pending, error) {
	var request pb.ReportEventRequest
	if err := proto.Unmarshal(data, &request); err != nil {
		return nil, errors.New("invalid pending audit event")
	}
	reservation := request.GetReservation()
	if request.GetSource() != c.source || reservation.GetEventId() <= 0 || reservation.GetTicket() == "" {
		return nil, errors.New("invalid audit reservation for this source")
	}
	return &Pending{client: c, request: &request}, nil
}

type Receipt struct {
	EventID  int64  `json:"eventId,string"`
	TraceID  string `json:"traceId"`
	Accepted bool   `json:"accepted"`
}

// Prepare 准备待发送审计事件并固化可重试的上报请求。
func (o *Operation) Prepare(ctx context.Context, result Result) (*Pending, error) {
	elapsed := time.Since(o.started).Milliseconds()
	if result.EventType == "" {
		result.EventType = "OPERATION"
	}
	switch result.EventType {
	case "OPERATION", "LOGIN", "BEHAVIOR":
	default:
		return nil, errors.New("unsupported audit event type")
	}
	switch result.Outcome {
	case Success, Failed, Unknown:
	default:
		return nil, errors.New("audit outcome must be explicit")
	}
	hasTarget := result.Target.ID != "" || result.Target.Type != ""
	needsTarget := o.request == nil || hasTarget
	if (result.catalogID == 0 && result.catalogAction == "" && !identifier.MatchString(result.ActionKey)) || len(result.Target.ID) > 128 || len(result.Target.Type) > 128 ||
		(needsTarget && (result.Target.ID == "" || result.Target.Type == "")) {
		return nil, errors.New("invalid actionKey or target")
	}
	if (result.MenuCode != "" && !identifier.MatchString(result.MenuCode)) ||
		(result.ModuleCode != "" && !identifier.MatchString(result.ModuleCode)) {
		return nil, errors.New("invalid audit menuCode or moduleCode")
	}
	audit := auditFields{Realm: o.identity.Realm, ActorID: o.identity.ActorID, IP: o.identity.IP,
		MenuCode: result.MenuCode, ModuleCode: result.ModuleCode, ActionKey: result.ActionKey, Target: result.Target, DurationMS: elapsed}
	if result.Outcome == Failed {
		audit.FailReason = result.failReason
	}
	fields, err := json.Marshal(struct {
		Audit struct {
			auditFields
			*eventMetadata
		} `json:"audit"`
		Login    *LoginReport   `json:"login,omitempty"`
		Behavior map[string]any `json:"behavior,omitempty"`
	}{Audit: struct {
		auditFields
		*eventMetadata
	}{audit, o.metadata()}, Login: result.login, Behavior: result.behavior})
	if err != nil {
		return nil, err
	}
	before, err := snapshot(result.BeforeSnapshot)
	if err != nil {
		return nil, fmt.Errorf("before snapshot: %w", err)
	}
	after, err := snapshot(result.AfterSnapshot)
	if err != nil {
		return nil, fmt.Errorf("after snapshot: %w", err)
	}
	if len(fields)+len(before)+len(after) > 64<<10 {
		return nil, errors.New("audit JSON exceeds 64 KiB")
	}
	request := &pb.ReportEventRequest{
		Source: o.client.source, EventType: result.EventType, SiteCode: o.identity.SiteCode,
		Outcome: result.Outcome, OccurredAtUnixMs: o.started.UnixMilli(),
		Fields: fields, BeforeSnapshot: before, AfterSnapshot: after,
	}
	if result.catalogID > 0 || result.catalogAction != "" {
		request.ActionKey = result.catalogAction
		request.CatalogId, request.DescriptionKey, request.TraceId = result.catalogID, result.description, o.traceID
		return &Pending{client: o.client, request: request}, nil
	}
	res, err := o.client.rpc.ReserveEventIds(reportingContext(ctx), &pb.ReserveEventIdsRequest{Source: o.client.source, Count: 1, TraceId: o.traceID})
	if err != nil {
		return nil, err
	}
	if len(res.GetReservations()) != 1 || res.GetReservations()[0].GetEventId() <= 0 {
		return nil, errors.New("invalid audit reservation response")
	}
	request.Reservation = res.GetReservations()[0]
	return &Pending{client: o.client, request: request}, nil
}

// Report 准备一次事件，上报未获确认时复用原预分配凭证重试，保持事件 ID 一致。
func (o *Operation) Report(ctx context.Context, result Result) (Receipt, error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()

	pending, err := o.Prepare(ctx, result)
	if err != nil {
		return Receipt{}, err
	}
	receipt, err := pending.Send(ctx)
	if ctx.Err() == nil && (err != nil || !receipt.Accepted) {
		receipt, err = pending.Send(ctx)
	}
	if err != nil {
		return Receipt{}, fmt.Errorf("deliver audit event %d: %w", pending.EventID(), err)
	}
	if !receipt.Accepted {
		return receipt, fmt.Errorf("audit event %d was not accepted", pending.EventID())
	}
	return receipt, nil
}

// Send 发送已准备的审计事件并返回接收凭证。
func (p *Pending) Send(ctx context.Context) (Receipt, error) {
	res, err := p.client.rpc.ReportEvent(reportingContext(ctx), p.request)
	if err != nil {
		return Receipt{}, err
	}
	original := p.request.GetReservation()
	if res.GetEventId() <= 0 || (original != nil && (res.GetEventId() != original.GetEventId() || res.GetTraceId() != original.GetTraceId())) {
		return Receipt{}, errors.New("audit receipt does not match reservation")
	}
	return Receipt{res.GetEventId(), res.GetTraceId(), res.GetAccepted()}, nil
}

// reportingContext 移除出站 gRPC 元数据，避免向日志服务转发用户凭证。
func reportingContext(ctx context.Context) context.Context {
	// 清空上游 gRPC 元数据，避免把用户凭证传给 Log Center。
	return metadata.NewOutgoingContext(ctx, nil)
}

// snapshot 将业务快照编码为审计载荷。
func snapshot(value any) ([]byte, error) {
	if value == nil {
		return nil, nil
	}
	return json.Marshal(value)
}
