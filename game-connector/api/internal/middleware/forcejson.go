package middleware

import (
	"net/http"
	"strings"
)

// ForceJSON makes a request body be read as JSON whatever Content-Type the caller sent.
//
// go-zero's httpx.Parse reads a JSON body only when Content-Type says JSON, while the legacy Gin
// handlers bound the body as JSON regardless. A vendor that posts JSON as text/plain, form-encoded
// or with no content type would otherwise look like an empty request. Use it on routes whose
// vendor sends JSON bodies only.
func ForceJSON(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.ContentLength != 0 && !strings.Contains(strings.ToLower(r.Header.Get("Content-Type")), "json") {
			r.Header.Set("Content-Type", "application/json")
		}
		next(w, r)
	}
}
