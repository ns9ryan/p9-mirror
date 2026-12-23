// Package hostroute serves paths that several vendors share. Betby, TOP and a few others call the same
// URLs (/bet/make, /balance ...); the vendor is told apart by the request host (X-Forwarded-Host, else
// Host), e.g. "top.vendor.prod" -> "top.vendor". This is the legacy rule, kept so existing vendor
// configurations keep working.
package hostroute

import (
	"net/http"
	"strings"

	"github.com/zeromicro/go-zero/rest/httpx"
)

// Routes maps a host key ("top.vendor") to that vendor's handlers by action name.
type Routes map[string]map[string]http.HandlerFunc

// Key drops the environment part of a host: "top.vendor.prod:443" -> "top.vendor".
func Key(host string) string {
	if i := strings.IndexByte(host, ':'); i >= 0 {
		host = host[:i]
	}
	parts := strings.Split(host, ".")
	if len(parts) >= 3 {
		return strings.Join(parts[:len(parts)-1], ".")
	}
	return host
}

// Dispatch answers with the handler registered for the request host and action. An unknown host is
// HTTP 400 {"error":"unknown vendor"}; a vendor without that action is 404 {"error":"action not supported"}.
func Dispatch(routes Routes, action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		host := r.Header.Get("X-Forwarded-Host")
		if host == "" {
			host = r.Host
		}
		v, ok := routes[Key(host)]
		if !ok {
			httpx.WriteJsonCtx(r.Context(), w, http.StatusBadRequest, map[string]string{"error": "unknown vendor"})
			return
		}
		h, ok := v[action]
		if !ok {
			httpx.WriteJsonCtx(r.Context(), w, http.StatusNotFound, map[string]string{"error": "action not supported"})
			return
		}
		h(w, r)
	}
}
