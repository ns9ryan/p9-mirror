// Package vivo wires Vivo Gaming's callbacks to internal/logic/vivo. Each call is a GET (answered in XML) or a POST (answered in
// JSON) with its parameters in the query string, a JSON object or a form, so none of it goes through the JSON handler of
// vendorhttp: the parameters are read here and the logic's answer is written in the form the method asks for.
package vivo

import (
	"context"
	"io"
	"net/http"

	logic "oa.98ent.com/p9/game-connector/api/internal/logic/vivo"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	vv "oa.98ent.com/p9/game-connector/pkg/vendors/vivo"
)

// codeInternal is the failure of a request whose parameters cannot be read (Authenticate and GetBalance code it as a string).
const codeInternal = 399

func handle(sc *svc.ServiceContext, codeAsString bool, fn func(ctx context.Context, sc *svc.ServiceContext, p *vv.Params) vv.Reply) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var body []byte
		if r.Method != http.MethodGet {
			body, _ = io.ReadAll(r.Body)
		}
		p, err := vv.ParseParams(r.Method, r.URL.RawQuery, body)
		if err != nil {
			vv.Write(w, r.Method, nil, vv.Fail(codeInternal, codeAsString))
			return
		}
		vv.Write(w, r.Method, p, fn(r.Context(), sc, p))
	}
}

func AuthenticateHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return handle(sc, true, logic.Authenticate)
}

func AuthenticatePostHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return AuthenticateHandler(sc)
}

func ChangeBalanceHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return handle(sc, false, logic.ChangeBalance)
}

func ChangeBalancePostHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return ChangeBalanceHandler(sc)
}

func GetStatusHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return handle(sc, false, logic.GetStatus)
}

func GetStatusPostHandler(sc *svc.ServiceContext) http.HandlerFunc { return GetStatusHandler(sc) }

func GetBalanceHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return handle(sc, true, logic.GetBalance)
}

func GetBalancePostHandler(sc *svc.ServiceContext) http.HandlerFunc { return GetBalanceHandler(sc) }
