package antidote

import (
	"math"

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

// swapSizing is how much of a source to sell. steps counts SwapStep units
// (1% each) of the source's value, so there is no float drift in the loop.
// amount may be zero when a budget of zero leaves nothing to trade.
type swapSizing struct {
	steps    int64
	maxSteps int64           // the most steps the cap and the budget allow
	amount   decimal.Decimal // USD, unrounded
	partial  bool            // true when a cap stops it short of the target
}

// sizeSwap sizes a hedge paid by selling part of a source, with no new money.
//
// Moving M from a source that returns r_src into an asset that returns r_a
// changes the loss by M*(r_a - r_src) and leaves V0 as it is. Asking for tau:
//
//	M     = (tau*V0 - dV) / (r_a - r_src)
//	x_min = ceil_to_step(M / V_src, 0.01)
//
// The amount sold is x * V_src, with x in whole steps from 1% up to
// maxFraction. If x_min is above that cap, or the amount is above the budget,
// it uses the largest step allowed and marks the result partial. It returns
// false when r_a <= r_src, because then the swap cannot help.
func sizeSwap(v0, dV, tau, ra, rsrc float64, vsrc decimal.Decimal, maxFraction float64, budget *decimal.Decimal) (swapSizing, bool) {
	if ra <= rsrc {
		return swapSizing{}, false
	}
	maxSteps := int64(math.Round(maxFraction / SwapStep))
	if budget != nil {
		// Whole steps whose amount fits in the budget: floor(budget / (vsrc / 100)).
		fits, _ := budget.Mul(decimal.NewFromInt(100)).QuoRem(vsrc, 0)
		maxSteps = min(maxSteps, fits.IntPart())
	}

	needed := (tau*v0 - dV) / (domain.ToFloat(vsrc) * (ra - rsrc)) // x_min, as a fraction
	// The small subtraction keeps a value like 0.12000000000000001 from costing an extra step.
	minSteps := max(1, int64(math.Ceil(needed/SwapStep-1e-9)))

	steps, partial := minSteps, false
	if minSteps > maxSteps {
		steps, partial = maxSteps, true
	}
	return swapSizing{steps: steps, maxSteps: maxSteps, amount: vsrc.Mul(decimal.New(steps, -2)), partial: partial}, true
}
