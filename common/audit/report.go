package audit

import (
	"context"
	"errors"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/common/i18n"
	"oa.98ent.com/p9/common/xerr"
	"regexp"
	"strings"
	"time"
	"unicode"
)

// Outcome records the result of the business action.
type Outcome uint8

const (
	Success Outcome = iota + 1
	Failed
	Unknown
)

// Event holds the fields shared by all three audit scenarios.
type Event struct {
	CatalogID   int64
	ActionKey   string
	Description string
	StartedAt   time.Time
	Outcome     Outcome
}

type Login struct {
	Account      string
	SubjectType  string
	LoginType    int32
	FailReason   string
	ActorID      string
	ActorAccount string
	ActorType    string
}

type Operation struct {
	TargetType string
	TargetID   string
	FailReason string
	Before     any
	After      any
}

type Behavior struct {
	Ext map[string]any
}

// Reporter delivers audit events using the application's configured transport.
type Reporter interface {
	ReportLogin(context.Context, Event, Login) error
	ReportOperation(context.Context, Event, Operation) error
	ReportBehavior(context.Context, Event, Behavior) error
}

// SetFailureDictLoader installs the error dictionary in a reporting RPC
// process. Bound cold-cache loads so they leave time for the report RPC.
func SetFailureDictLoader(load i18n.DictLoader) {
	i18n.SetDictLoader(func(ctx context.Context, code, group, lang string) (map[string]string, error) {
		ctx, cancel := context.WithTimeout(ctx, 250*time.Millisecond)
		defer cancel()
		return load(ctx, code, group, lang)
	})
}

func ReportLogin(ctx context.Context, reporter Reporter, event Event, login Login) error {
	return report(ctx, reporter, func(ctx context.Context) error {
		if login.FailReason != "" {
			login.FailReason = chineseFailureReason(ctx, login.FailReason)
		}
		return reporter.ReportLogin(ctx, event, login)
	})
}

// ReportLoginResult derives the audit outcome from the authentication result.
func ReportLoginResult(ctx context.Context, reporter Reporter, event Event, login Login, businessErr error) error {
	event.Outcome = Success
	if businessErr != nil {
		event.Outcome = Failed
		if login.FailReason == "" {
			login.FailReason = operationFailReason(businessErr)
		}
	}
	return ReportLogin(ctx, reporter, event, login)
}

func ReportOperation(ctx context.Context, reporter Reporter, event Event, operation Operation) error {
	return report(ctx, reporter, func(ctx context.Context) error {
		if operation.FailReason != "" {
			operation.FailReason = chineseFailureReason(ctx, operation.FailReason)
		}
		return reporter.ReportOperation(ctx, event, operation)
	})
}

// ReportOperationResult derives the audit outcome from the business error.
func ReportOperationResult(ctx context.Context, reporter Reporter, event Event, operation Operation, businessErr error) error {
	event.Outcome = Success
	if businessErr != nil {
		event.Outcome = Failed
		if operation.FailReason == "" {
			operation.FailReason = operationFailReason(businessErr)
		}
	}
	return ReportOperation(ctx, reporter, event, operation)
}

var errorKey = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*(\.[A-Za-z][A-Za-z0-9_]*)+$`)

func operationFailReason(err error) string {
	var business *xerr.Error
	if errors.As(err, &business) && business != nil && business.Status >= 400 && business.Status < 500 &&
		len(business.Message) <= 255 && (errorKey.MatchString(business.Message) || hasChinese(business.Message)) {
		return business.Message
	}
	var rpcError interface{ GRPCStatus() *status.Status }
	if errors.As(err, &rpcError) && rpcError.GRPCStatus() != nil {
		st := rpcError.GRPCStatus()
		switch st.Code() {
		case codes.InvalidArgument, codes.NotFound, codes.AlreadyExists, codes.PermissionDenied,
			codes.Unauthenticated, codes.FailedPrecondition, codes.ResourceExhausted, codes.Aborted:
			if msg := st.Message(); len(msg) <= 255 && (errorKey.MatchString(msg) || hasChinese(msg)) {
				return msg
			}
			return "grpc." + st.Code().String()
		}
	}
	return "common.internalError"
}

func chineseFailureReason(ctx context.Context, reason string) string {
	reason = strings.TrimSpace(reason)
	if hasChinese(reason) {
		return reason
	}
	if len(reason) <= 128 && errorKey.MatchString(reason) {
		code := i18n.CodeOperator
		if claims := ctxdata.ClaimsFromCtx(ctx); claims != nil && claims.IsPlatform {
			code = i18n.CodePlatform
		}
		message := i18n.TG(i18n.WithLang(ctx, i18n.LangZH), code, i18n.GroupError, reason)
		if hasChinese(message) {
			return message
		}
	}
	switch reason {
	case "common.badRequest", "common.invalidParam", "grpc.InvalidArgument":
		return "请求参数错误"
	case "common.unauthorized", "grpc.Unauthenticated":
		return "未登录或登录已失效"
	case "common.forbidden", "grpc.PermissionDenied":
		return "无权限执行此操作"
	case "common.notFound", "grpc.NotFound":
		return "请求的资源不存在"
	case "common.already_exists", "grpc.AlreadyExists":
		return "记录已存在"
	case "grpc.FailedPrecondition":
		return "当前状态不允许执行此操作"
	case "common.too_many_requests", "grpc.ResourceExhausted":
		return "请求过于频繁"
	case "common.internalError":
		return "系统内部错误"
	default:
		return "操作失败"
	}
}

func hasChinese(value string) bool {
	return strings.ContainsFunc(value, func(r rune) bool { return unicode.Is(unicode.Han, r) })
}

func ReportBehavior(ctx context.Context, reporter Reporter, event Event, behavior Behavior) error {
	return report(ctx, reporter, func(ctx context.Context) error {
		return reporter.ReportBehavior(ctx, event, behavior)
	})
}

func report(ctx context.Context, reporter Reporter, send func(context.Context) error) error {
	if reporter == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
	defer cancel()
	return send(ctx)
}
