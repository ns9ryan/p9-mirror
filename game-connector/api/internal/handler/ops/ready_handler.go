package ops

import (
	"net/http"

	"oa.98ent.com/p9/game-connector/api/internal/svc"
)

// ReadyHandler is the liveness/readiness probe. It answers plain text, as the legacy gateway did,
// and needs no logic layer.
func ReadyHandler(_ *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ready"))
	}
}
