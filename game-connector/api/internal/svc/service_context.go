// Package svc is the api binary's service context.
package svc

import (
	"context"

	"oa.98ent.com/p9/game-connector/api/internal/middleware"
	"oa.98ent.com/p9/game-connector/pkg/config"
	"oa.98ent.com/p9/game-connector/pkg/deps"
)

// ServiceContext is the shared dependency set (pkg/deps) that handlers and logic read.
//
// It is an alias, not a wrapper struct: ~90 test files build `&svc.ServiceContext{VendorDB: d}` literals and
// Go cannot set promoted fields in a composite literal. The few fields only the api uses (BoAuth, ForceJSON)
// are plain fields on deps.Deps, set below, and are nil in the rpc binary.
type ServiceContext = deps.Deps

// NewServiceContext opens every dependency and adds the api-only middleware. It returns an error instead of
// panicking so main can log which dependency failed.
func NewServiceContext(b config.Bootstrap, c *config.Config) (*ServiceContext, error) {
	s, err := deps.New(b, c)
	if err != nil {
		return nil, err
	}
	s.ForceJSON = middleware.ForceJSON
	s.BoAuth = middleware.BoAuth(func(ctx context.Context, token string) error {
		_, err := s.AdminAuth.Verify(ctx, token)
		return err
	})
	return s, nil
}
