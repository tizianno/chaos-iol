package proposal

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/tizianno/chaos-iol/internal/antidote"
	"github.com/tizianno/chaos-iol/internal/domain"
	"github.com/tizianno/chaos-iol/internal/engine"
)

// Source is what the impact analysis needs from the catalog. *catalog.Catalog
// implements it.
type Source interface {
	engine.ProfileResolver
	Scenarios() []domain.Scenario
	Antidotes() []domain.AntidoteDef
}

// NamedPortfolio is a portfolio with the name it is reported under.
type NamedPortfolio struct {
	Name      string
	Portfolio domain.Portfolio
}

// Hedge is what the optimizer proposed for a portfolio, in CASH_INJECTION mode
// with the default target.
type Hedge struct {
	Status domain.Status `json:"status"`
	// Antidotes are the symbols of the proposals, best first.
	Antidotes []string `json:"antidotes"`
	// TopAmountUSD is the amount of the best proposal, or empty without one.
	TopAmountUSD string `json:"top_amount_usd"`
	TopPartial   bool   `json:"top_partial"`
	Reason       string `json:"reason,omitempty"`
}

// Snapshot is the stress test of one portfolio under one set of betas.
type Snapshot struct {
	WorstScenarioID string `json:"worst_scenario_id"`
	// WorstDrawdown is a fraction: -0.12 is a loss of 12%.
	WorstDrawdown        float64           `json:"worst_drawdown"`
	DominantFactor       domain.RiskFactor `json:"dominant_factor"`
	HHIFactor            float64           `json:"hhi_factor"`
	FDI                  float64           `json:"fdi"`
	FalseDiversification bool              `json:"false_diversification_detected"`
	Hedge                Hedge             `json:"hedge"`
}

// ScenarioDelta is the drawdown of one scenario before and after, as fractions.
type ScenarioDelta struct {
	ID     string  `json:"id"`
	Before float64 `json:"before"`
	After  float64 `json:"after"`
}

// FixtureImpact compares one portfolio under the catalog betas and under the
// proposed ones.
type FixtureImpact struct {
	Name      string          `json:"name"`
	Before    Snapshot        `json:"before"`
	After     Snapshot        `json:"after"`
	Scenarios []ScenarioDelta `json:"scenarios"`
}

// AlertFlipped reports whether the false-diversification alert changes.
func (f FixtureImpact) AlertFlipped() bool {
	return f.Before.FalseDiversification != f.After.FalseDiversification
}

// WorstChanged reports whether another scenario becomes the worst.
func (f FixtureImpact) WorstChanged() bool {
	return f.Before.WorstScenarioID != f.After.WorstScenarioID
}

// TopAntidoteChanged reports whether the best antidote, or the status, changes.
func (f FixtureImpact) TopAntidoteChanged() bool {
	b, a := f.Before.Hedge, f.After.Hedge
	return b.Status != a.Status || top(b.Antidotes) != top(a.Antidotes)
}

func top(symbols []string) string {
	if len(symbols) == 0 {
		return ""
	}
	return symbols[0]
}

// Impact runs every portfolio twice, with the catalog betas and with the
// proposed ones, and returns the two results side by side, sorted by name. It
// stops with an error if the context ends, and never returns a partial result.
func Impact(ctx context.Context, src Source, entries []Entry, portfolios []NamedPortfolio) ([]FixtureImpact, error) {
	proposed := NewOverlay(src, entries)
	out := make([]FixtureImpact, 0, len(portfolios))
	for _, np := range portfolios {
		before, beforeDD, err := snapshot(ctx, src, src, np.Portfolio)
		if err != nil {
			return nil, fmt.Errorf("portfolio %q with the catalog betas: %w", np.Name, err)
		}
		after, afterDD, err := snapshot(ctx, src, proposed, np.Portfolio)
		if err != nil {
			return nil, fmt.Errorf("portfolio %q with the proposed betas: %w", np.Name, err)
		}
		deltas := make([]ScenarioDelta, 0, len(beforeDD))
		for id, b := range beforeDD {
			deltas = append(deltas, ScenarioDelta{ID: id, Before: round(b, statDecimals), After: round(afterDD[id], statDecimals)})
		}
		slices.SortFunc(deltas, func(a, b ScenarioDelta) int { return strings.Compare(a.ID, b.ID) })
		out = append(out, FixtureImpact{Name: np.Name, Before: before, After: after, Scenarios: deltas})
	}
	slices.SortFunc(out, func(a, b FixtureImpact) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

// snapshot runs the stress test and the hedge search with one resolver. It
// returns the drawdown of every scenario by ID.
func snapshot(ctx context.Context, src Source, resolver engine.ProfileResolver, p domain.Portfolio) (Snapshot, map[string]float64, error) {
	// One worker, so the run does not depend on the machine.
	eng := engine.New(src.Scenarios(), resolver, 0, 1, nil)
	ev, err := eng.Evaluate(p, nil)
	if err != nil {
		return Snapshot{}, nil, fmt.Errorf("evaluate: %w", err)
	}
	if len(ev.Scenarios) == 0 {
		return Snapshot{}, nil, errors.New("evaluate: no scenarios")
	}
	drawdowns := make(map[string]float64, len(ev.Scenarios))
	for _, s := range ev.Scenarios {
		drawdowns[s.ID] = s.DrawdownUSD
	}
	worst := ev.Worst()

	req, err := domain.NewAntidoteRequest(domain.AntidoteRequest{Mode: domain.ModeCashInjection})
	if err != nil {
		return Snapshot{}, nil, fmt.Errorf("hedge request: %w", err)
	}
	res, err := antidote.New(eng, resolver, src.Antidotes(), nil).Find(ctx, p, req)
	if err != nil {
		return Snapshot{}, nil, fmt.Errorf("hedge search: %w", err)
	}
	hedge := Hedge{Status: res.Status, Antidotes: []string{}, Reason: res.Reason}
	for _, pr := range res.Proposals {
		hedge.Antidotes = append(hedge.Antidotes, pr.Antidote)
	}
	if len(res.Proposals) > 0 {
		hedge.TopAmountUSD = res.Proposals[0].AmountUSD.StringFixed(2)
		hedge.TopPartial = res.Proposals[0].Partial
	}
	return Snapshot{
		WorstScenarioID:      ev.Scenarios[worst].ID,
		WorstDrawdown:        round(ev.Scenarios[worst].DrawdownUSD, statDecimals),
		DominantFactor:       ev.SPOF.DominantFactor,
		HHIFactor:            round(ev.SPOF.HHIFactor, statDecimals),
		FDI:                  round(ev.SPOF.FDI, statDecimals),
		FalseDiversification: ev.SPOF.FalseDiversification,
		Hedge:                hedge,
	}, drawdowns, nil
}
