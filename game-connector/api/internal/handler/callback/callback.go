// Package callback is the handler shape of a vendor callback whose money flow is ledger/callback. It sits on
// vendorhttp.Post, so body parsing, vendorhttp.Header/Body and the special reply types work as before.
package callback

import (
	"context"
	"net/http"

	"oa.98ent.com/p9/game-connector/api/internal/handler/vendorhttp"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	ledger "oa.98ent.com/p9/game-connector/pkg/ledger/callback"
)

// Vendor is what one vendor endpoint does around the money flow.
type Vendor[Req, D any] interface {
	// Open verifies the request and reads it, in the vendor's own order.
	Open(ctx context.Context, sc *svc.ServiceContext, req *Req) (D, error)
	// Reply builds the vendor's answer. After an Open error, d is the zero value.
	Reply(ctx context.Context, d D, res ledger.Result, err error) any
}

// Step maps the request onto one money operation.
type Step[D any] func(ctx context.Context, sc *svc.ServiceContext, d D) (ledger.Result, error)

// Route is Open, then step, then Reply. badBody answers a body that cannot be parsed.
func Route[Req, D any](sc *svc.ServiceContext, v Vendor[Req, D], badBody any, step Step[D]) http.HandlerFunc {
	return vendorhttp.Post(sc, badBody, func(ctx context.Context, sc *svc.ServiceContext, req *Req) any {
		d, err := v.Open(ctx, sc, req)
		if err != nil {
			var zero D
			return v.Reply(ctx, zero, ledger.Result{}, err)
		}
		res, err := step(ctx, sc, d)
		return v.Reply(ctx, d, res, err)
	})
}
