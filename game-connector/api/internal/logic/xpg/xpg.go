// Package xpg holds the logic behind XPG's wallet callbacks.
//
// XPG dictates the response bodies, so these methods return the body to send (any) instead of
// an error: failures are HTTP 200 with {"code": n, "message": "..."}.
package xpg

import (
	"oa.98ent.com/p9/game-connector/api/internal/types"
	"oa.98ent.com/p9/game-connector/pkg/util/money"
	vxpg "oa.98ent.com/p9/game-connector/pkg/vendors/xpg"
)

// Failure codes XPG understands.
const (
	codeError        = 210 // bad request, unknown user, duplicate, or any other failure
	codeInsufficient = 206
)

func failure(code int, msg string) map[string]any {
	return map[string]any{"code": code, "message": msg}
}

// balanceBody builds the success body: the balance floored to XPG's cents.
func balanceBody(account string, yuan float64) types.XpgBalanceRes {
	return types.XpgBalanceRes{Account: account, Balance: money.FloorMinor(yuan, 2)}
}

// cents converts XPG's integer scores (cents) to yuan.
func cents(v int64) float64 { return float64(v) / vxpg.Scale }
