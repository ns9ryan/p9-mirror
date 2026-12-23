// 本文件负责操作审计的请求分类、计时与结束上报。
package sdk

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"google.golang.org/grpc/metadata"
)

// StartOptions 指定事件类型、默认目标类型、模块和操作前快照。
type StartOptions struct {
	TargetType     string
	ModuleCode     string
	EventType      string
	BeforeSnapshot any
}

const (
	actionKeyHeader  = "x-audit-action-key"
	moduleCodeHeader = "x-audit-module-code"
)

// ActionKeyFromPath 将 API 目录路径转换为审计动作键，沿用 v2 接口原有的无版本动作键。
func ActionKeyFromPath(path string) string {
	path = strings.TrimSuffix(path, "/v2")
	return strings.ReplaceAll(strings.TrimPrefix(path, "/"), "/", ".")
}

type requestClassificationKey struct{}

type requestClassification struct {
	actionKey, moduleCode string
}

// RequestMiddleware 从服务的路由目录解析分类，并保存到 HTTP 请求上下文。
func RequestMiddleware(resolve func(method, path string) (actionKey, moduleCode string)) func(http.HandlerFunc) http.HandlerFunc {
	return func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			actionKey, moduleCode := resolve(r.Method, r.URL.Path)
			if actionKey != "" {
				ctx := context.WithValue(r.Context(), requestClassificationKey{}, requestClassification{actionKey, moduleCode})
				r = r.WithContext(ctx)
			}
			next(w, r)
		}
	}
}

// ForwardRequestClassification 将当前 HTTP 请求的审计分类传给执行操作的内部 RPC。
func ForwardRequestClassification(ctx context.Context) context.Context {
	if route, ok := ctx.Value(requestClassificationKey{}).(requestClassification); ok {
		return WithRPCClassification(ctx, route.actionKey, route.moduleCode)
	}
	return ctx
}

// WithRPCClassification 将 API 目录中的动作和模块传给本次内部 RPC。
func WithRPCClassification(ctx context.Context, actionKey, moduleCode string) context.Context {
	md, _ := metadata.FromOutgoingContext(ctx)
	if md == nil {
		md = metadata.MD{}
	}
	md.Set(actionKeyHeader, actionKey)
	if moduleCode == "" {
		md.Delete(moduleCodeHeader)
	} else {
		md.Set(moduleCodeHeader, moduleCode)
	}
	return metadata.NewOutgoingContext(ctx, md)
}

// StartedOperation 保存审计开始时的身份、时间和分类。
type StartedOperation struct {
	operation *Operation
	result    Result
}

// Start 从当前上下文取得操作人身份，并从调用时开始计时。客户端为空时跳过审计。
func (c *Client) Start(ctx context.Context, actionKey string, options StartOptions) *StartedOperation {
	return c.StartAt(ctx, time.Now(), actionKey, options)
}

// StartRequest 使用当前 HTTP 路由的分类开始审计，业务只需指定目标类型。
func (c *Client) StartRequest(ctx context.Context, targetType string) *StartedOperation {
	route, ok := ctx.Value(requestClassificationKey{}).(requestClassification)
	if !ok {
		return nil
	}
	return c.Start(ctx, route.actionKey, StartOptions{TargetType: targetType, ModuleCode: route.moduleCode})
}

// StartAt 使用业务开始时间计时，适用于登录等需要执行后才能确认操作人的场景。
func (c *Client) StartAt(ctx context.Context, started time.Time, actionKey string, options StartOptions) *StartedOperation {
	if c == nil {
		return nil
	}
	op, err := c.BeginAt(ctx, started)
	if err != nil {
		slog.WarnContext(ctx, "audit operation could not start", "source", c.source, "actionKey", actionKey, "error", err)
		return nil
	}
	moduleCode := options.ModuleCode
	if values := metadata.ValueFromIncomingContext(ctx, actionKeyHeader); len(values) == 1 && identifier.MatchString(values[0]) {
		actionKey = values[0]
		if modules := metadata.ValueFromIncomingContext(ctx, moduleCodeHeader); len(modules) == 1 && identifier.MatchString(modules[0]) {
			moduleCode = modules[0]
		}
	}
	return &StartedOperation{operation: op, result: Result{
		ActionKey: actionKey, EventType: options.EventType, Target: Target{Type: options.TargetType},
		ModuleCode: moduleCode, BeforeSnapshot: options.BeforeSnapshot,
	}}
}

// Done 根据业务错误完成审计。用 defer 调用时，传入命名返回错误的地址。
// 目标 ID 或快照在执行后才生成时，用 defer 闭包在退出时取值。
func (op *StartedOperation) Done(ctx context.Context, businessErr *error, targetID string, afterData any) {
	op.DoneTarget(ctx, businessErr, "", targetID, afterData)
}

// DoneTarget 允许根据业务结果覆盖目标类型。上报失败只记录本地 WARN。
func (op *StartedOperation) DoneTarget(ctx context.Context, businessErr *error, targetType, targetID string, afterData any) {
	if op == nil {
		return
	}
	result := op.result
	result.Outcome = Success
	if businessErr != nil && *businessErr != nil {
		result.Outcome = Failed
	}
	if targetType != "" {
		result.Target.Type = targetType
	}
	result.Target.ID = targetID
	result.AfterSnapshot = afterData
	if _, err := op.operation.Report(ctx, result); err != nil {
		slog.WarnContext(ctx, "audit report failed", "source", op.operation.client.source, "actionKey", result.ActionKey, "error", err)
	}
}
