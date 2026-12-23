package lucifergaming

import (
	"context"

	"oa.98ent.com/p9/game-connector/pkg/ledger/walletflow"
	"oa.98ent.com/p9/game-connector/pkg/util/validbet"

	"github.com/zeromicro/go-zero/core/logx"
)

// Confirmer is the wallet call that records a valid bet. *walletflow.Flow implements it.
type Confirmer interface {
	ConfirmValid(ctx context.Context, in walletflow.ConfirmIn) error
}

// ConfirmValidBet works out the valid bet of a settled order and reports it. Priority: the turnover the vendor sent, then the providers
// that always count in full, then the category fallback (a slot or a fishing game counts in full), else 0. cat looks up a game's category
// (0 when unknown). betAmt is the whole stake of the order's append chain: the wallet only sees the head leg.
func ConfirmValidBet(ctx context.Context, f Confirmer, cat func(ctx context.Context, gameCode string) int64, gameCode, providerCode, settleBetID, username string, effectiveTurnover, betAmt float64) {
	valid := 0.0
	switch {
	case effectiveTurnover > 0:
		valid = effectiveTurnover
	case FullyValid(providerCode):
		valid = betAmt
	default:
		if v, now := validbet.ResolveFallback(nil, cat(ctx, gameCode), betAmt); now {
			valid = v
		}
	}
	if err := f.ConfirmValid(ctx, walletflow.ConfirmIn{VenCode: VenCodeOf(providerCode), Username: username, GameKey: gameCode, OrderKey: settleBetID, Valid: valid, BetCap: betAmt}); err != nil {
		logx.WithContext(ctx).Infof("[cb|lucifergaming|u=%s|k=%s] ConfirmValid failed bet_id=%s valid=%.4f: %v", username, settleBetID, settleBetID, valid, err)
	}
}
