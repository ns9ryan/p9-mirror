// Package usertoken holds the player routes that mint a vendor's own token (as opposed to a launch URL).
// Every answer is HTTP 200 {code, msg, info}.
package usertoken

import (
	"context"

	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
	"oa.98ent.com/p9/game-connector/pkg/vendors/betby"
)

const (
	codeSuccess = 1
	codeFailed  = 10003
)

type tokenData struct {
	Token   string `json:"token"`
	BrandId string `json:"brand_id"`
}

// TokenBetby mints the Betby player token for the HTTP route (kept for testing). It checks nothing about the
// player or their country: game-user-service does that and calls the gRPC GetSportsToken.
func TokenBetby(ctx context.Context, sc *svc.ServiceContext, req *types.TokenBetbyReq) *types.TokenResp {
	tok, brand, err := MintBetby(ctx, sc, req.Param.UserId)
	if err != nil {
		return &types.TokenResp{Code: codeFailed, Msg: "Betby Game Login Error: " + err.Error()}
	}
	return &types.TokenResp{Code: codeSuccess, Msg: "success", Info: tokenData{Token: tok, BrandId: brand}}
}

// MintBetby signs the Betby player token. It checks nothing about the player.
func MintBetby(ctx context.Context, sc *svc.ServiceContext, userID string) (token, brandID string, err error) {
	return betby.Mint(ctx, sc.VendorCfg, sc.BetbyKeys, userID)
}
