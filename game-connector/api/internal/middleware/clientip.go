// Package middleware holds the gateway's HTTP middleware.
package middleware

import (
	"context"
	"net"
	"net/http"
	"strings"
)

type ctxKey struct{}
type uaKey struct{}

// ClientIP stores the caller's IP on the request context. Same rule the legacy Gin
// engine applied with its default trust-all proxy setting: leftmost X-Forwarded-For,
// then X-Real-IP, then the socket address.
func ClientIP(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := context.WithValue(r.Context(), ctxKey{}, clientIP(r))
		ctx = context.WithValue(ctx, uaKey{}, r.UserAgent())
		next(w, r.WithContext(ctx))
	}
}

// IPFrom returns the IP stored by ClientIP ("" if the middleware did not run).
func IPFrom(ctx context.Context) string {
	ip, _ := ctx.Value(ctxKey{}).(string)
	return ip
}

// UserAgentFrom returns the caller's User-Agent stored by ClientIP ("" if the middleware did not run).
func UserAgentFrom(ctx context.Context) string {
	ua, _ := ctx.Value(uaKey{}).(string)
	return ua
}

func clientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		first, _, _ := strings.Cut(xff, ",")
		if ip := net.ParseIP(strings.TrimSpace(first)); ip != nil {
			return ip.String()
		}
	}
	if ip := net.ParseIP(strings.TrimSpace(r.Header.Get("X-Real-IP"))); ip != nil {
		return ip.String()
	}
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err != nil {
		return strings.TrimSpace(r.RemoteAddr)
	}
	return host
}
