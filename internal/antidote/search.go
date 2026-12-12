package antidote

import (
	"cmp"
	"slices"

	"github.com/shopspring/decimal"

	"github.com/tizianno/chaos-iol/internal/domain"
	"github.com/tizianno/chaos-iol/internal/engine"
)

// swapPositionSources is how many of the biggest losers can fund a swap.
const swapPositionSources = 2

// tally counts why hedges were turned down, so that an empty result can say
// why instead of just being empty.
type tally struct {
	cannotReachTau int // the asset does not return more than tau, or more than the source
	noWholeUnit    int // rounding left less than one unit to sell or buy
	nothingToSpend int // a budget of zero
	noImprovement  int // the guard: the worst scenario did not improve
	hurtsAnother   int // the guard: another scenario fell below its floor, or became the new worst
}

func (t *tally) add(o tally) {
	t.cannotReachTau += o.cannotReachTau
	t.noWholeUnit += o.noWholeUnit
	t.nothingToSpend += o.nothingToSpend
	t.noImprovement += o.noImprovement
	t.hurtsAnother += o.hurtsAnother
}

// count records a guard rejection.
func (t *tally) count(r rejection) {
	switch r {
	case rejectedNoImprovement:
		t.noImprovement++
	case rejectedFloor, rejectedNewWorst:
		t.hurtsAnother++
	}
}

// hedgesFor sizes, rounds, simulates, and checks one candidate in the mode of
// the request. It returns every hedge that passed the guard, at most one per
// source, and what it had to turn down.
func (o *Optimizer) hedgesFor(p domain.Portfolio, req domain.AntidoteRequest, before engine.Evaluation, worst int, s domain.Scenario, c candidate) ([]hedge, tally, error) {
	price, err := quotePriceUSD(req.Quotes, c.def.Symbol, p.FXRateCCL)
	if err != nil {
		return nil, tally{}, err
	}
	ra, err := o.engine.ReturnUSD(c.def.Symbol, s)
	if err != nil {
		return nil, tally{}, err
	}
	v0 := domain.ToFloat(before.TotalUSD)
	dV := domain.ToFloat(before.Scenarios[worst].ImpactUSD)

	if req.Mode == domain.ModeCashInjection {
		h, injTally, injErr := o.injection(p, req, before, worst, c.def.Symbol, price, v0, dV, ra)
		if h == nil {
			return nil, injTally, injErr
		}
		return []hedge{*h}, injTally, injErr
	}

	sources, err := o.swapSources(p, before, worst)
	if err != nil {
		return nil, tally{}, err
	}
	var out []hedge
	var total tally
	for _, sl := range sources {
		if sl.src.symbol == c.def.Symbol {
			continue
		}
		rsrc, retErr := o.engine.ReturnUSD(sl.src.symbol, s)
		if retErr != nil {
			return nil, tally{}, retErr
		}
		h, swapTally, swapErr := o.swap(p, req, before, worst, c.def.Symbol, sl, price, v0, dV, ra, rsrc)
		total.add(swapTally)
		if swapErr != nil {
			return nil, total, swapErr
		}
		if h != nil {
			out = append(out, *h)
		}
	}
	return out, total, nil
}

// injection sizes a hedge paid with new money.
func (o *Optimizer) injection(p domain.Portfolio, req domain.AntidoteRequest, before engine.Evaluation, worst int, antidote string, price *decimal.Decimal, v0, dV, ra float64) (*hedge, tally, error) {
	var t tally
	size, ok, err := sizeInjection(v0, dV, req.TargetMaxDrawdown, ra, req.MaxBudgetUSD)
	if err != nil {
		return nil, t, err
	}
	if !ok {
		t.cannotReachTau++
		return nil, t, nil
	}
	if !size.amount.IsPositive() {
		t.nothingToSpend++
		return nil, t, nil
	}
	ex, ok := execute(antidote, source{kind: domain.SourceNewMoney}, size.amount, price)
	if !ok {
		t.noWholeUnit++
		return nil, t, nil
	}
	h, rej, err := o.assess(p, before, worst, req.TargetMaxDrawdown, antidote, source{kind: domain.SourceNewMoney}, ex)
	if err != nil || rej != accepted {
		t.count(rej)
		return nil, t, err
	}
	return &h, t, nil
}

// sourceLine is a place a swap can take money from, and the most of it that
// may be sold.
type sourceLine struct {
	src         source
	value       decimal.Decimal // USD
	maxFraction float64
}

// swapSources lists where a swap may take money: the idle cash lines, then
// the biggest losing positions in the worst scenario. Cash is deterministic
// because lines come sorted by symbol, and the losers are ordered by loss and
// then by symbol.
func (o *Optimizer) swapSources(p domain.Portfolio, before engine.Evaluation, worst int) ([]sourceLine, error) {
	var out []sourceLine
	var losers []int
	changes := before.Scenarios[worst].LineChangeUSD
	for i, l := range before.Lines {
		switch {
		case l.Symbol == domain.SymbolCashARS || l.Symbol == domain.SymbolCashUSD:
			if l.ValueUSD.IsPositive() {
				out = append(out, sourceLine{src: source{kind: domain.SourceCash, symbol: l.Symbol}, value: l.ValueUSD, maxFraction: SwapMaxFractionCash})
			}
		case changes[i].IsNegative():
			losers = append(losers, i)
		}
	}
	slices.SortFunc(losers, func(a, b int) int {
		if c := changes[a].Cmp(changes[b]); c != 0 {
			return c // the most negative first
		}
		return cmp.Compare(before.Lines[a].Symbol, before.Lines[b].Symbol)
	})
	for _, i := range losers[:min(len(losers), swapPositionSources)] {
		l := before.Lines[i]
		idx := slices.IndexFunc(p.Positions, func(pos domain.Position) bool { return pos.Symbol == l.Symbol })
		unit, err := positionUnitPriceUSD(p.Positions[idx], p.FXRateCCL)
		if err != nil {
			return nil, err
		}
		out = append(out, sourceLine{src: source{kind: domain.SourcePosition, symbol: l.Symbol, unitPriceUSD: unit}, value: l.ValueUSD, maxFraction: SwapMaxFraction})
	}
	return out, nil
}

// swap sizes a hedge paid by selling part of one source. Because rounding to
// whole units changes the result, it walks the 1% steps upward from the
// formula's size and keeps the first step whose rounded trade reaches tau. If
// none does, it keeps the largest step that passed the guard, as a partial.
func (o *Optimizer) swap(p domain.Portfolio, req domain.AntidoteRequest, before engine.Evaluation, worst int, antidote string, sl sourceLine, price *decimal.Decimal, v0, dV, ra, rsrc float64) (*hedge, tally, error) {
	var t tally
	size, ok := sizeSwap(v0, dV, req.TargetMaxDrawdown, ra, rsrc, sl.value, sl.maxFraction, req.MaxBudgetUSD)
	if !ok {
		t.cannotReachTau++
		return nil, t, nil
	}
	if size.maxSteps < 1 {
		t.nothingToSpend++
		return nil, t, nil
	}
	var best *hedge
	for n := size.steps; n <= size.maxSteps; n++ {
		ex, ok := execute(antidote, sl.src, sl.value.Mul(decimal.New(n, -2)), price)
		if !ok {
			t.noWholeUnit++
			continue
		}
		h, rej, err := o.assess(p, before, worst, req.TargetMaxDrawdown, antidote, sl.src, ex)
		if err != nil {
			return nil, t, err
		}
		if rej != accepted {
			t.count(rej)
			continue
		}
		if h.reachesTau {
			return &h, t, nil
		}
		best = &h
	}
	return best, t, nil
}
