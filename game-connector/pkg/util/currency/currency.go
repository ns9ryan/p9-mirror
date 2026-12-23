// Package currency provides helpers for reconciling the currency a vendor
// operates in against the currency a user's wallet account is denominated in.
//
// The gateway only supports a single cross-currency case: the USD <-> USDT pair,
// which is treated 1:1 (no FX math). All other cross-currency combinations are
// rejected. Same-currency (e.g. VND/VND) is always allowed.
package currency

import (
	"fmt"
	"strings"
)

// Normalize trims surrounding whitespace and upper-cases a currency code.
func Normalize(s string) string {
	return strings.ToUpper(strings.TrimSpace(s))
}

// ParseList splits a comma-separated currency string (e.g. "usdt,usd") into a
// normalized slice, dropping empty entries.
func ParseList(s string) []string {
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if c := Normalize(p); c != "" {
			out = append(out, c)
		}
	}
	return out
}

// IsUsdLike reports whether c is part of the interchangeable USD/USDT pair.
// UST is included as an alias some vendors (e.g. KA) use for USDT.
func IsUsdLike(c string) bool {
	c = Normalize(c)
	return c == "USD" || c == "USDT" || c == "UST"
}

// Resolve picks the vendor-facing currency that is compatible with the user's
// currency, and validates the pair in one step.
//
// Rules:
//  1. if userCurrency is directly supported by the vendor -> use it (same currency)
//  2. else if both sides are USD-like -> use the vendor's USD-like variant (USD<->USDT)
//  3. else -> error (unsupported cross-currency pair)
func Resolve(vendorCurrencies []string, userCurrency string) (string, error) {
	userCurrency = Normalize(userCurrency)
	if userCurrency == "" {
		return "", fmt.Errorf("currency resolve: empty user currency")
	}
	if len(vendorCurrencies) == 0 {
		return "", fmt.Errorf("currency resolve: no vendor currencies configured")
	}

	// 1. exact match (covers same-currency case, e.g. VND/VND).
	for _, vc := range vendorCurrencies {
		if Normalize(vc) == userCurrency {
			return Normalize(vc), nil
		}
	}

	// 2. USD <-> USDT, treated 1:1.
	if IsUsdLike(userCurrency) {
		for _, vc := range vendorCurrencies {
			if IsUsdLike(vc) {
				return Normalize(vc), nil
			}
		}
	}

	// 3. unsupported pair.
	return "", fmt.Errorf("currency mismatch: user=%s vendor=%v", userCurrency, vendorCurrencies)
}
