// Package money converts between yuan (float64, what vendors and handlers use) and the
// integer minor units game-vendor-service stores (yuan x 10000).
package money

import "math"

// Scale is the platform wallet precision: 1 yuan = 10000 minor units.
const Scale = 10000

// ToMinor converts yuan to minor units, rounding to the nearest unit (undoes float noise).
func ToMinor(yuan float64) int64 { return int64(math.Round(yuan * Scale)) }

// ToYuan converts minor units back to yuan.
func ToYuan(minor int64) float64 { return float64(minor) / Scale }

// FloorMinor floors a wallet balance (yuan, up to 4dp) to integer 10^-dp units (dp=2 -> cents),
// for dp 0..4. It first rounds to exact minor units, because a balance is always units/Scale
// and float64 only approximates that (0.29*100 == 28.999999999999996); flooring after that never
// rounds the real balance up and has no further representation error.
func FloorMinor(v float64, dp int) int64 {
	units := ToMinor(v)
	step := int64(math.Pow10(4 - dp))
	q := units / step
	if units%step < 0 {
		q--
	}
	return q
}

// FloorBal floors a balance to dp decimals; it never rounds up.
func FloorBal(v float64, dp int) float64 {
	return float64(FloorMinor(v, dp)) / math.Pow10(dp)
}
