package engine

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/shopspring/decimal"

	"github.com/tizianno/chaos-iol/internal/domain"
)

// outcome is the result of one scenario over a book. The per-holding slices
// follow the order of book.holdings.
type outcome struct {
	id          string
	name        string
	impactUSD   decimal.Decimal
	impactARS   decimal.Decimal
	drawdownUSD float64 // fraction of the starting value, negative when losing
	drawdownARS float64
	holdingUSD  []decimal.Decimal // change in value of each holding
	holdingARS  []decimal.Decimal
	clamped     []bool
}

// drawdown returns the drawdown in the base currency.
func (o outcome) drawdown(base domain.Currency) float64 {
	if base == domain.ARS {
		return o.drawdownARS
	}
	return o.drawdownUSD
}

// holdingChange returns the change in value of each holding in the base currency.
func (o outcome) holdingChange(base domain.Currency) []decimal.Decimal {
	if base == domain.ARS {
		return o.holdingARS
	}
	return o.holdingUSD
}

// runScenario applies one scenario to every holding.
//
// Change in value:  dV_X = sum over holdings of V_i_X * r_i_X   (X is USD or ARS)
// Drawdown:         Drawdown_X = dV_X / V0_X
func (b book) runScenario(s domain.Scenario) (outcome, error) {
	o := outcome{
		id:         s.ID,
		name:       s.Name,
		holdingUSD: make([]decimal.Decimal, len(b.holdings)),
		holdingARS: make([]decimal.Decimal, len(b.holdings)),
		clamped:    make([]bool, len(b.holdings)),
	}
	for i, h := range b.holdings {
		r, err := returnIn(h.profile, s)
		if err != nil {
			return outcome{}, err
		}
		rUSD, err := domain.FromFloat(r.usd)
		if err != nil {
			return outcome{}, fmt.Errorf("return of %s in %s: %w", h.symbol, s.ID, err)
		}
		rARS, err := domain.FromFloat(r.ars)
		if err != nil {
			return outcome{}, fmt.Errorf("return of %s in %s: %w", h.symbol, s.ID, err)
		}
		o.holdingUSD[i] = h.valueUSD.Mul(rUSD)
		o.holdingARS[i] = h.valueARS.Mul(rARS)
		o.impactUSD = o.impactUSD.Add(o.holdingUSD[i])
		o.impactARS = o.impactARS.Add(o.holdingARS[i])
		o.clamped[i] = r.clamped
	}
	o.drawdownUSD = domain.ToFloat(o.impactUSD) / domain.ToFloat(b.totalUSD)
	o.drawdownARS = domain.ToFloat(o.impactARS) / domain.ToFloat(b.totalARS)
	return o, nil
}

// rankOutcomes sorts scenarios from the worst drawdown to the best. Equal
// drawdowns are ordered by scenario ID, so the first one is always the same
// worst scenario.
func rankOutcomes(outcomes []outcome, base domain.Currency) {
	slices.SortFunc(outcomes, func(a, b outcome) int {
		if c := cmp.Compare(a.drawdown(base), b.drawdown(base)); c != 0 {
			return c
		}
		return cmp.Compare(a.id, b.id)
	})
}

// lossShares attributes the loss of a scenario to its holdings.
//
// c_i = abs(dV_i) / sum over losing holdings j of abs(dV_j)
//
// A holding that does not lose has a share of zero. If nothing loses, every
// share is zero.
func lossShares(o outcome, base domain.Currency) []float64 {
	changes := o.holdingChange(base)
	shares := make([]float64, len(changes))
	var total decimal.Decimal
	for _, dV := range changes {
		if dV.IsNegative() {
			total = total.Add(dV.Abs())
		}
	}
	if total.IsZero() {
		return shares
	}
	denominator := domain.ToFloat(total)
	for i, dV := range changes {
		if dV.IsNegative() {
			shares[i] = domain.ToFloat(dV.Abs()) / denominator
		}
	}
	return shares
}

// selectScenarios returns the scenarios named by ids, or all of them when ids
// is empty. An unknown ID is an error. It trusts the IDs to be unique, because
// domain.NewAttackRequest rejects a repeated one; a repeat would give two rows
// for the same scenario.
func selectScenarios(all []domain.Scenario, ids []string) ([]domain.Scenario, error) {
	if len(ids) == 0 {
		return all, nil
	}
	byID := make(map[string]domain.Scenario, len(all))
	for _, s := range all {
		byID[s.ID] = s
	}
	picked := make([]domain.Scenario, 0, len(ids))
	for _, id := range ids {
		s, ok := byID[id]
		if !ok {
			return nil, fmt.Errorf("%w: %q", domain.ErrUnknownScenario, id)
		}
		picked = append(picked, s)
	}
	return picked, nil
}
