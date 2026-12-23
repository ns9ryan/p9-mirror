// Package vendorhttp is the one handler shape every vendor callback uses: read the JSON body, call the
// vendor's logic, answer with whatever body that vendor dictates.
//
// go-zero's own error handling is not used: each vendor has its own error body and almost always
// answers HTTP 200, so the logic returns the finished body and a bad request gets the vendor's
// "invalid request" body.
package vendorhttp

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/url"

	"oa.98ent.com/p9/game-connector/api/internal/svc"

	"github.com/zeromicro/go-zero/rest/httpx"
)

type headerKey struct{}
type bodyKey struct{}
type queryKey struct{}

// Body returns the raw request body inside the logic (for vendors whose signature covers it).
func Body(ctx context.Context) []byte {
	b, _ := ctx.Value(bodyKey{}).([]byte)
	return b
}

// Query returns a URL query parameter inside the logic (for vendors that sign in the query string).
func Query(ctx context.Context, name string) string {
	q, _ := ctx.Value(queryKey{}).(url.Values)
	return q.Get(name)
}

// Header returns a request header inside the logic (for vendors that authenticate with one).
func Header(ctx context.Context, name string) string {
	h, _ := ctx.Value(headerKey{}).(http.Header)
	return h.Get(name)
}

// Status lets a logic answer with an HTTP status other than 200 (a few vendors expect one).
type Status struct {
	Code int
	Body any
}

// Raw lets a logic answer with a body it encoded itself (XML, HTML, a signed JSON) and its own content type, status
// and response headers.
type Raw struct {
	Code        int
	ContentType string
	Header      map[string]string
	// Raw lets a logic answer with a body it encoded itself (XML, HTML) and its own content type and status.
	Body []byte
}

// Post makes a handler for a route that takes a JSON body of type Req. badBody is what the vendor
// gets when the body cannot be read.
func Post[Req any](sc *svc.ServiceContext, badBody any, logic func(ctx context.Context, sc *svc.ServiceContext, req *Req) any) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// Keep the raw bytes for signature checks; the server already caps the body size (MaxBytes).
		raw, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(bytes.NewReader(raw))
		var req Req
		if err := httpx.Parse(r, &req); err != nil {
			write(w, r, badBody)
			return
		}
		ctx := context.WithValue(context.WithValue(context.WithValue(r.Context(), headerKey{}, r.Header), bodyKey{}, raw), queryKey{}, r.URL.Query())
		write(w, r, logic(ctx, sc, &req))
	}
}

// RawJSON is a body written as it is (a legacy answer that is not one JSON value, such as two objects back to back).
type RawJSON []byte

// write answers HTTP 200 with the body, or with the status a Status carries.
func write(w http.ResponseWriter, r *http.Request, out any) {
	if raw, ok := out.(Raw); ok {
		if raw.ContentType != "" {
			w.Header().Set("Content-Type", raw.ContentType)
		}
		for k, v := range raw.Header {
			w.Header().Set(k, v)
		}
		w.WriteHeader(raw.Code)
		_, _ = w.Write(raw.Body)
		return
	}
	if st, ok := out.(Status); ok {
		httpx.WriteJsonCtx(r.Context(), w, st.Code, st.Body)
		return
	}
	if raw, ok := out.(RawJSON); ok {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_, _ = w.Write(raw)
		return
	}
	httpx.OkJsonCtx(r.Context(), w, out)
}
