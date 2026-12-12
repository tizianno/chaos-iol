package engine

import (
	"cmp"
	"slices"

	"github.com/shopspring/decimal"

	"github.com/tizianno/chaos-iol/internal/domain"
)

// Line is one holding of an evaluated portfolio.
type Line struct {
	Symbol   string
	Profile  domain.AssetProfile
	ValueUSD decimal.Decimal
}

// ScenarioEval is the outcome of one scenario in an evaluation.
type ScenarioEval struct {
	ID          string
	DrawdownUSD float64 // fraction of the starting value, negative when losing
	ImpactUSD   decimal.Decimal
	// LineChangeUSD is the change in value of each line, in the order of
	// Evaluation.Lines.
	LineChangeUSD []decimal.Decimal
	// DominantLoss is the factor that costs the most in this scenario, or
	// empty when no factor costs anything.
	DominantLoss domain.RiskFactor
}

// Evaluation is a portfolio after optional trades, run through every scenario.
// It is what the optimizer reads to size a hedge and to check its effects.
type Evaluation struct {
	TotalUSD  decimal.Decimal
	Lines     []Line         // sorted by symbol
	Scenarios []ScenarioEval // in the order of Engine.Scenarios
	SPOF      domain.SPOF
}

// Worst returns the index of the worst scenario: the lowest drawdown, with a
// tie going to the lowest scenario ID.
func (ev Evaluation) Worst() int {
	worst := 0
	for i, s := range ev.Scenarios {
		w := ev.Scenarios[worst]
		if c := cmp.Compare(s.DrawdownUSD, w.DrawdownUSD); c < 0 || (c == 0 && s.ID < w.ID) {
			worst = i
		}
	}
	return worst
}

// Scenarios returns the scenarios the engine runs, in a fixed order.
func (e *Engine) Scenarios() []domain.Scenario { return slices.Clone(e.scenarios) }

// ReturnUSD returns the return of one symbol in one scenario, as a fraction
// in USD terms. The symbol does not have to be in any portfolio.
func (e *Engine) ReturnUSD(symbol string, s domain.Scenario) (float64, error) {
	r, err := returnIn(e.resolver.Resolve(symbol), s)
	return r.usd, err
}

// Evaluate applies the trades to a copy of the portfolio and runs every
// scenario over the result, one after the other. It spawns no goroutines, so
// the optimizer can call it from its own workers. With no trades it
// describes the portfolio as it is.
func (e *Engine) Evaluate(p domain.Portfolio, trades []Trade) (Evaluation, error) {
	b, err := newBook(p, e.resolver)
	if err != nil {
		return Evaluation{}, err
	}
	if len(trades) > 0 {
		if b, err = b.apply(trades, e.resolver); err != nil {
			return Evaluation{}, err
		}
	}

	ev := Evaluation{
		TotalUSD:  b.totalUSD,
		Lines:     make([]Line, 0, len(b.holdings)),
		Scenarios: make([]ScenarioEval, 0, len(e.scenarios)),
		SPOF:      b.concentration(),
	}
	for _, h := range b.holdings {
		ev.Lines = append(ev.Lines, Line{Symbol: h.symbol, Profile: h.profile, ValueUSD: h.valueUSD})
	}
	for _, s := range e.scenarios {
		o, scenarioErr := b.runScenario(s)
		if scenarioErr != nil {
			return Evaluation{}, scenarioErr
		}
		dominant, _ := b.dominantLossFactor(s)
		ev.Scenarios = append(ev.Scenarios, ScenarioEval{
			ID:            o.id,
			DrawdownUSD:   o.drawdownUSD,
			ImpactUSD:     o.impactUSD,
			LineChangeUSD: o.holdingUSD,
			DominantLoss:  dominant,
		})
	}
	return ev, nil
}
