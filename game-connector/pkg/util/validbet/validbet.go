// Package validbet computes 有效投注额 (valid bet / 洗码量) for one round.
//
// Primary entry point: GetValidBet(BetDetail) — tries vendor-reported value first,
// falls back to hedge computation from bet legs.
// This is Phase 1 of the valid_bet_plan: global hedge table, float64, single-round.
package validbet

import "math"

// BetItem is one leg of a round: a canonical option label and its stake (yuan).
type BetItem struct {
	Option string  // normalized canonical label: "庄","闲","大","小",...
	Amount float64 // yuan
}

// BetDetail carries everything needed to resolve valid bet for one bet record.
// Populated by each vendor's FetchSettledRounds from the raw API response.
type BetDetail struct {
	VendorCode   string             // e.g. "DBLIVE" — for logging only
	BetID        string             // vendor bet/order ID — for logging only
	VendorFields map[string]float64 // raw numeric fields from the vendor record
	Legs         []BetItem          // per-option bet amounts; nil if vendor doesn't expose legs
}

// GetValidBet resolves 有效投注额 for a single bet record:
//  1. Vendor-reported value if any known field is present in VendorFields.
//  2. Computed from Legs via hedge deduction otherwise.
//
// Returns 0 when neither is available (e.g. refund/tie with no legs).
func GetValidBet(d BetDetail) float64 {
	if v, ok := ExtractVendorValidBet(d.VendorFields); ok {
		return v
	}
	return Compute(d.Legs)
}

// hedgePairs maps a canonical option → its opposing-group key.
// Options absent here are non-hedge (和/对子/单点数字…) and count in full.
// ponytail: global table; split per vendor×game in Phase 2 if a game disagrees.
var hedgePairs = map[string]string{
	"庄": "庄闲", "闲": "庄闲",
	"大": "大小", "小": "大小",
	"单": "单双", "双": "单双",
	"龙": "龙虎", "虎": "龙虎",
	"红": "红黑", "黑": "红黑",
	"快": "快慢", "慢": "快慢",
}

// Compute returns the valid bet (有效投注额) for one round from raw bet legs.
//   - For each hedge group: valid += |sum(sideA) − sum(sideB)|
//   - If only one side of a hedge group appears: count in full.
//   - Non-hedge options: count in full.
func Compute(items []BetItem) float64 {
	groupTotals := make(map[string]map[string]float64) // group → option → total
	var nonHedge float64

	for _, item := range items {
		group, ok := hedgePairs[item.Option]
		if !ok {
			nonHedge += item.Amount
			continue
		}
		if groupTotals[group] == nil {
			groupTotals[group] = make(map[string]float64)
		}
		groupTotals[group][item.Option] += item.Amount
	}

	var valid float64
	for _, sides := range groupTotals {
		if len(sides) == 1 {
			for _, v := range sides {
				valid += v
			}
			continue
		}
		// Two sides: valid = |A − B|.
		var a, b float64
		i := 0
		for _, v := range sides {
			if i == 0 {
				a = v
			} else {
				b = v
			}
			i++
		}
		valid += math.Abs(a - b)
	}
	return valid + nonHedge
}

// ResolveFallback decides the valid bet when the vendor supplied no inline value.
// The caller is responsible for checking vendor-supplied fields first.
//   - hedge-able legs present               → Compute(legs), confirm now
//   - cat 3 (电子/slot) or cat 10 (捕鱼/fishing) → betAmount, confirm now (skip if ≤ 0)
//   - otherwise                             → 0, false (defer to sweeper)
func ResolveFallback(legs []BetItem, catId int64, betAmount float64) (amount float64, confirmNow bool) {
	if len(legs) > 0 {
		return Compute(legs), true
	}
	if catId == 3 || catId == 10 || catId == 2 {
		return betAmount, betAmount > 0
	}
	return 0, false
}

// ExtractVendorValidBet scans VendorFields for a known valid-bet key.
// Returns (value, true) on first hit; trusts 0 (full hedge) per plan's open decision.
// ponytail: top-level keys only; nested paths (e.g. data.validBet) are Phase 2.
func ExtractVendorValidBet(fields map[string]float64) (float64, bool) {
	for _, k := range []string{
		"valid_bet", "validBet", "valid_bet_amount",
		"turnover", "rolling", "effective_turnover",
	} {
		if v, ok := fields[k]; ok {
			return v, true
		}
	}
	return 0, false
}
