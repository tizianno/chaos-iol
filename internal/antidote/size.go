package antidote

import (
	"github.com/shopspring/decimal"

	"github.com/tizianno/chaos-iol/internal/domain"
)

// sizing is the amount of a hedge, in USD and before any rounding to whole
// units. partial is true when a budget cut it short of the target.
type sizing struct {
	amount  decimal.Decimal
	partial bool
}

// sizeInjection sizes a hedge paid with new money.
//
// Adding C of an asset that returns r_a in the worst scenario changes the
// portfolio to (dV + C*r_a) / (V0 + C). Asking that to equal tau gives
//
//	C = (tau*V0 - dV) / (r_a - tau)
//
// v0 is the starting value, dV the change in value in the worst scenario
// (negative), and tau the drawdown to reach. The hedge only works when
// r_a > tau; otherwise it returns false. A nil budget means no cap. A budget
// below C caps the amount and marks the result partial.
func sizeInjection(v0, dV, tau, ra float64, budget *decimal.Decimal) (sizing, bool, error) {
	if ra <= tau {
		return sizing{}, false, nil
	}
	amount, err := domain.FromFloat((tau*v0 - dV) / (ra - tau))
	if err != nil {
		return sizing{}, false, err
	}
	if budget != nil && amount.GreaterThan(*budget) {
		return sizing{amount: *budget, partial: true}, true, nil
	}
	return sizing{amount: amount}, true, nil
}
