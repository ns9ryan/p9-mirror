package middleware

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"oa.98ent.com/p9/game-connector/pkg/bo"

	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/rest"
	"github.com/zeromicro/go-zero/rest/httpx"
)

const maxAuthBody = 1 << 20

// BoAuth protects back-office routes. The admin token is read from credential.token in the JSON
// body (where the legacy clients send it), or from an "Authorization: Bearer" header. verify
// decides; any failure, or an unreadable body, answers HTTP 401 and the handler never runs.
// The body is put back so the handler can still parse it.
func BoAuth(verify func(ctx context.Context, token string) error) rest.Middleware {
	return func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
			if r.Body != nil {
				body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxAuthBody))
				if err != nil {
					deny(w, r)
					return
				}
				r.Body = io.NopCloser(bytes.NewReader(body))
				var env struct {
					Credential struct {
						Token string `json:"token"`
					} `json:"credential"`
				}
				if json.Unmarshal(body, &env) == nil && env.Credential.Token != "" {
					token = env.Credential.Token
				}
			}
			if token == "" {
				deny(w, r)
				return
			}
			if err := verify(r.Context(), token); err != nil {
				logx.WithContext(r.Context()).Infof("[bo] auth rejected %s: %v", r.URL.Path, err)
				deny(w, r)
				return
			}
			next(w, r)
		}
	}
}

func deny(w http.ResponseWriter, r *http.Request) {
	httpx.WriteJsonCtx(r.Context(), w, http.StatusUnauthorized, bo.Body{Code: bo.CodeParam, Msg: "unauthorized"})
}
