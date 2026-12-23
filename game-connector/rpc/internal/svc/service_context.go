// Package svc is the rpc binary's service context.
package svc

import (
	"context"

	"oa.98ent.com/p9/game-connector/pkg/deps"
	"oa.98ent.com/p9/game-connector/pkg/vendors/betby"
	"oa.98ent.com/p9/game-connector/rpc/internal/config"
	"oa.98ent.com/p9/game-connector/rpc/internal/hqsync"
)

// SportsMinter signs a sportsbook player token and returns it with the brand id.
type SportsMinter func(ctx context.Context, userID string) (token, brandID string, err error)

// ServiceContext is what the rpc logic reads: the shared dependencies (embedded; Launch and VendorDB are what
// the two services use) plus the catalog reader and the sports token signer.
type ServiceContext struct {
	Config config.Config // the rpc yaml; the embedded Deps.Config is the etcd settings
	*deps.Deps
	HQSync      *hqsync.Reader
	SportsToken SportsMinter
}

// NewServiceContext wires the rpc-only parts on top of the shared dependencies.
func NewServiceContext(c config.Config, d *deps.Deps) *ServiceContext {
	return &ServiceContext{
		Config: c,
		Deps:   d,
		HQSync: hqsync.New(d.VendorDB),
		SportsToken: func(ctx context.Context, userID string) (string, string, error) {
			return betby.Mint(ctx, d.VendorCfg, d.BetbyKeys, userID)
		},
	}
}
