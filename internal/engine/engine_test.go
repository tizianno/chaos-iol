package engine

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/tizianno/chaos-iol/internal/domain"
)

// profileResolver returns known profiles, and a fallback profile otherwise.
type profileResolver map[string]domain.AssetProfile

func (r profileResolver) Resolve(symbol string) domain.AssetProfile {
	if p, ok := r[symbol]; ok {
		p.Symbol, p.Resolution = symbol, domain.ResolvedCatalog
		return p
	}
	return domain.AssetProfile{Symbol: symbol, Class: domain.ClassUnknown, NativeCurrency: domain.USD, Resolution: domain.ResolvedFallback}
}

func testResolver() profileResolver {
	return profileResolver{
		domain.SymbolCashARS: {Class: domain.ClassCash, NativeCurrency: domain.ARS},
		domain.SymbolCashUSD: {Class: domain.ClassCash, NativeCurrency: domain.USD},
		"GLD": {Class: domain.ClassCEDEAR, NativeCurrency: domain.USD, Sensitivities: map[domain.RiskFactor]float64{
			domain.FactorCommodities: 0.9, domain.FactorUSBroad: 0.05,
		}},
	}
}

func testScenarios() []domain.Scenario {
	return []domain.Scenario{
		{ID: "us_tech_crash", Name: "US tech sell-off", Shocks: map[domain.RiskFactor]float64{
			domain.FactorUSTech: -0.18, domain.FactorUSBroad: -0.09, domain.FactorCommodities: 0.03,
		}},
		{ID: "fx_jump_25", Name: "CCL jump", Shocks: map[domain.RiskFactor]float64{domain.FactorFXCCL: 0.25}},
	}
}

func testPortfolio() domain.Portfolio {
	return domain.Portfolio{
		Positions: []domain.Position{{Symbol: "GLD", Quantity: dec("10"), MarketValue: dec("1000"), Currency: domain.USD}},
		CashARS:   dec("125000"),
		CashUSD:   dec("50"),
		FXRateCCL: dec("1250"),
	}
}

func newTestEngine(workers int) *Engine {
	return New(testScenarios(), testResolver(), time.Second, workers, slog.New(slog.NewTextHandler(&strings.Builder{}, nil)))
}

// Numbers by hand: 100 USD of pesos loses 20 when the CCL rises 25%, so
// fx_jump_25 is the worst scenario. GLD gains 1000 * 0.0225 = 22.50 in the
// tech crash. In the worst scenario the pesos are the only loser.
func TestRun(t *testing.T) {
	t.Parallel()

	got, err := newTestEngine(2).Run(context.Background(), testPortfolio(), domain.AttackRequest{})
	if err != nil {
		t.Fatalf("Run() error = %v; want nil", err)
	}
	if got.WorstScenarioID != "fx_jump_25" {
		t.Errorf("Run() worst scenario = %q; want fx_jump_25", got.WorstScenarioID)
	}
	if len(got.Scenarios) != 2 || got.Scenarios[0].ID != "fx_jump_25" || got.Scenarios[1].ID != "us_tech_crash" {
		t.Fatalf("Run() scenarios = %+v; want fx_jump_25 then us_tech_crash", got.Scenarios)
	}
	if want := dec("-20"); !got.Scenarios[0].ImpactUSD.Equal(want) {
		t.Errorf("Run() fx_jump_25 impact USD = %s; want %s", got.Scenarios[0].ImpactUSD, want)
	}
	if want := dec("22.5"); !got.Scenarios[1].ImpactUSD.Equal(want) {
		t.Errorf("Run() us_tech_crash impact USD = %s; want %s", got.Scenarios[1].ImpactUSD, want)
	}
	if want := -20.0 / 1150; !near(got.Scenarios[0].DrawdownUSD, want) {
		t.Errorf("Run() fx_jump_25 drawdown = %v; want %v", got.Scenarios[0].DrawdownUSD, want)
	}
	symbols := []string{got.Positions[0].Symbol, got.Positions[1].Symbol, got.Positions[2].Symbol}
	if strings.Join(symbols, ",") != "CASH_ARS,CASH_USD,GLD" {
		t.Errorf("Run() position order = %v; want sorted by symbol", symbols)
	}
	if !near(got.Positions[0].LossShare, 1) || got.Positions[2].LossShare != 0 {
		t.Errorf("Run() loss shares = %v and %v; want 1 for CASH_ARS and 0 for GLD", got.Positions[0].LossShare, got.Positions[2].LossShare)
	}
	if got.Warnings == nil || got.BaseCurrency != domain.USD {
		t.Errorf("Run() warnings nil %v, base currency %q; want non-nil warnings and USD", got.Warnings == nil, got.BaseCurrency)
	}
}

// The same input must give the same bytes, whatever the worker count.
func TestRun_Deterministic(t *testing.T) {
	t.Parallel()

	render := func(workers int) string {
		got, err := newTestEngine(workers).Run(context.Background(), testPortfolio(), domain.AttackRequest{})
		if err != nil {
			t.Fatalf("Run(workers=%d) error = %v; want nil", workers, err)
		}
		b, err := json.Marshal(got)
		if err != nil {
			t.Fatalf("json.Marshal() error = %v; want nil", err)
		}
		return string(b)
	}
	one, again, many := render(1), render(1), render(8)
	if one != again || one != many {
		t.Errorf("Run() output differs between runs or worker counts:\n1 worker : %s\nagain    : %s\n8 workers: %s", one, again, many)
	}
}

// A cancelled or timed-out run must not return something that looks complete.
func TestRun_CancelledReturnsNoResult(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	got, err := newTestEngine(2).Run(ctx, testPortfolio(), domain.AttackRequest{})
	if !errors.Is(err, domain.ErrTimeout) {
		t.Errorf("Run() error = %v; want ErrTimeout", err)
	}
	if got.WorstScenarioID != "" || len(got.Scenarios) != 0 {
		t.Errorf("Run() result = %+v; want an empty result", got)
	}
}

func TestRun_UnknownScenario(t *testing.T) {
	t.Parallel()

	_, err := newTestEngine(1).Run(context.Background(), testPortfolio(), domain.AttackRequest{ScenarioIDs: []string{"nope"}})
	if !errors.Is(err, domain.ErrUnknownScenario) {
		t.Errorf("Run() error = %v; want ErrUnknownScenario", err)
	}
}

// An asset the catalog does not know is valued as risk-free. The user must be
// told, so it has to show up in the warnings.
func TestRun_WarnsAboutUnknownAssets(t *testing.T) {
	t.Parallel()

	p := testPortfolio()
	p.Positions = append(p.Positions, domain.Position{Symbol: "ZZZ", Quantity: dec("1"), MarketValue: dec("500"), Currency: domain.USD})
	got, err := newTestEngine(1).Run(context.Background(), p, domain.AttackRequest{})
	if err != nil {
		t.Fatalf("Run() error = %v; want nil", err)
	}
	found := false
	for _, w := range got.Warnings {
		found = found || strings.HasPrefix(w, "ZZZ is not in the catalog")
	}
	if !found {
		t.Errorf("Run() warnings = %v; want one about ZZZ", got.Warnings)
	}
}

// The cancelled-context test covers the path. This one covers the deadline
// itself: a run whose time limit has passed returns no result.
func TestRun_DeadlineReturnsNoResult(t *testing.T) {
	t.Parallel()

	e := New(testScenarios(), testResolver(), time.Nanosecond, 2, slog.New(slog.NewTextHandler(&strings.Builder{}, nil)))
	got, err := e.Run(context.Background(), testPortfolio(), domain.AttackRequest{})
	if !errors.Is(err, domain.ErrTimeout) || !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Run() error = %v; want ErrTimeout wrapping DeadlineExceeded", err)
	}
	if got.WorstScenarioID != "" || len(got.Scenarios) != 0 {
		t.Errorf("Run() result = %+v; want an empty result after the deadline", got)
	}
}
