package antidote

import (
	"cmp"
	"slices"

	"github.com/shopspring/decimal"

	"github.com/tizianno/chaos-iol/internal/domain"
	"github.com/tizianno/chaos-iol/internal/engine"
)

// tauEpsilon absorbs float noise when asking whether a hedge reached tau. A
// drawdown of -0.0800000000001 has reached -0.08.
const tauEpsilon = 1e-9

// moneyPlaces is how many decimals a reported amount keeps.
const moneyPlaces = 2

// hedge is one proposal that passed the guard, with what the ranking needs.
type hedge struct {
	proposal    domain.Proposal
	reachesTau  bool
	improvement float64         // DD_after(s*) - DD_before(s*), positive is better
	hhiGain     float64         // HHI_factor before - after, positive is less concentrated
	capitalUSD  decimal.Decimal // new money the user has to put in
	fromCash    bool
}

// assess simulates an executed hedge on the portfolio, runs the Side-Effect
// Guard on the result, and builds the proposal. Everything reported comes from
// the portfolio with the rounded trade applied, never from the unrounded size.
//
// The proposal is partial when the drawdown actually reached in the worst
// scenario is short of tau. That covers a budget cap and the effect of
// rounding down to whole units.
//
// A hedge the guard turns down returns its rejection and no hedge.
func (o *Optimizer) assess(p domain.Portfolio, before engine.Evaluation, worst int, tau float64, antidote string, src source, ex executed) (hedge, rejection, error) {
	after, err := o.engine.Evaluate(p, ex.trades)
	if err != nil {
		return hedge{}, accepted, err
	}

	ids := make([]string, len(before.Scenarios))
	beforeDD := make([]float64, len(before.Scenarios))
	afterDD := make([]float64, len(before.Scenarios))
	for i, s := range before.Scenarios {
		ids[i], beforeDD[i], afterDD[i] = s.ID, s.DrawdownUSD, after.Scenarios[i].DrawdownUSD
	}
	// The effects are written for people, so the guard gets names, not IDs.
	scenarios := o.engine.Scenarios()
	names := make([]string, len(scenarios))
	for i, sc := range scenarios {
		names[i] = sc.Name
	}
	v := guard(names, beforeDD, afterDD, worst, tau)
	if v.rejection != accepted {
		return hedge{}, v.rejection, nil
	}

	amountARS, err := domain.Convert(domain.Money{Amount: ex.spent, Currency: domain.USD}, domain.ARS, p.FXRateCCL)
	if err != nil {
		return hedge{}, accepted, err
	}
	matrix := make([]domain.MatrixRow, len(ids))
	for i := range ids {
		matrix[i] = domain.MatrixRow{ScenarioID: ids[i], DrawdownBefore: beforeDD[i], DrawdownAfter: afterDD[i]}
	}
	// Worst first, like the attack result; equal drawdowns go by ID.
	slices.SortFunc(matrix, func(a, b domain.MatrixRow) int {
		if c := cmp.Compare(a.DrawdownBefore, b.DrawdownBefore); c != 0 {
			return c
		}
		return cmp.Compare(a.ScenarioID, b.ScenarioID)
	})

	effects := v.sideEffects
	if effects == nil {
		effects = make([]string, 0)
	}
	reaches := afterDD[worst] >= tau-tauEpsilon
	h := hedge{
		proposal: domain.Proposal{
			Antidote:              antidote,
			SourceKind:            src.kind,
			SourceSymbol:          src.symbol,
			AmountUSD:             ex.spent.Round(moneyPlaces),
			AmountARS:             amountARS.Amount.Round(moneyPlaces),
			EstimatedQuantity:     ex.buyQuantity,
			SellQuantity:          ex.sellQuantity,
			SellPriceUsed:         ex.sellPriceUSD,
			ResidualAmount:        ex.residual.Round(moneyPlaces),
			QuotePriceUsed:        ex.buyPriceUSD,
			QuantityRequiresQuote: ex.needsQuote,
			TargetScenarioID:      ids[worst],
			Matrix:                matrix,
			SideEffects:           effects,
			Partial:               !reaches,
		},
		reachesTau:  reaches,
		improvement: afterDD[worst] - beforeDD[worst],
		hhiGain:     before.SPOF.HHIFactor - after.SPOF.HHIFactor,
		fromCash:    src.kind == domain.SourceCash,
	}
	if src.kind == domain.SourceNewMoney {
		h.capitalUSD = ex.spent
	}
	return h, accepted, nil
}
