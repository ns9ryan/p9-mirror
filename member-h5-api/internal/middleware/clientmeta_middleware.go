package middleware

import (
	"context"
	"net/http"

	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/common/utils"
)

// langContextKey 用于在 context 中存储语言信息的 key
type langContextKey struct{}

const (
	// DefaultLang 默认语言
	DefaultLang = "en"
)

// WithLang 将语言信息存储到 context 中
func WithLang(ctx context.Context, lang string) context.Context {
	if lang == "" {
		lang = DefaultLang
	}
	return context.WithValue(ctx, langContextKey{}, lang)
}

// GetLang 从 context 中获取语言信息
func GetLang(ctx context.Context) string {
	if lang, ok := ctx.Value(langContextKey{}).(string); ok && lang != "" {
		return lang
	}
	return DefaultLang
}

// ClientMeta 将 IP / User-Agent / X-Udid / 语言 写入上下文，供下游 RPC 读取。
func ClientMeta(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		ctx = ctxdata.WithClientIP(ctx, utils.ClientIP(r))
		ctx = ctxdata.WithUserAgent(ctx, r.UserAgent())
		ctx = ctxdata.WithUdid(ctx, r.Header.Get("X-Udid"))
		ctx = ctxdata.WithOperatorCode(ctx, r.Header.Get("X-Operator-Code"))
		// 从请求头中获取语言参数（x-lang），并存储到 context
		lang := r.Header.Get("x-lang")
		ctx = WithLang(ctx, lang)
		next(w, r.WithContext(ctx))
	}
}
