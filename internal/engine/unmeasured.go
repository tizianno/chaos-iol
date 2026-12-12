package engine

import (
	"fmt"

	"github.com/shopspring/decimal"

	"github.com/tizianno/chaos-iol/internal/domain"
)

// UnmeasuredShare is the part of the invested value, cash excluded, held in
// assets that fell back to the neutral profile. Their risk is not measured, so
// a result built on them can look safer than it is. It is 0 when nothing is
// invested.
func UnmeasuredShare(lines []Line) float64 {
	var invested, unmeasured decimal.Decimal
	for _, l := range lines {
		if l.Symbol == domain.SymbolCashARS || l.Symbol == domain.SymbolCashUSD {
			continue
		}
		invested = invested.Add(l.ValueUSD)
		if l.Profile.Resolution == domain.ResolvedFallback {
			unmeasured = unmeasured.Add(l.ValueUSD)
		}
	}
	if !invested.IsPositive() {
		return 0
	}
	const shareDigits = 6
	return domain.ToFloat(unmeasured.DivRound(invested, shareDigits))
}

// UnmeasuredNotice says how much of the invested value is not measured. It is
// the one wording used in the warnings and in the hedge result.
func UnmeasuredNotice(share float64) string {
	return fmt.Sprintf("%.0f%% of the invested value (cash excluded) is in assets that are not in the catalog, so their risk is not measured and the worst scenario may understate the real risk", share*100)
}

// lines returns the holdings in the form the optimizer reads.
func (b book) lines() []Line {
	out := make([]Line, 0, len(b.holdings))
	for _, h := range b.holdings {
		out = append(out, Line{Symbol: h.symbol, Profile: h.profile, ValueUSD: h.valueUSD})
	}
	return out
}
