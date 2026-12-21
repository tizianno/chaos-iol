package proposal

import (
	"context"
	"encoding/json"
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/shopspring/decimal"

	"github.com/tizianno/chaos-iol/internal/adapters/fixtures"
	"github.com/tizianno/chaos-iol/internal/catalog"
	"github.com/tizianno/chaos-iol/internal/domain"
)

// fakeSource is a catalog small enough to compute by hand.
type fakeSource struct {
	assets    map[string]domain.AssetProfile
	scenarios []domain.Scenario
	antidotes []domain.AntidoteDef
}

func (f fakeSource) Resolve(symbol string) domain.AssetProfile {
	p, ok := f.assets[symbol]
	if !ok {
		return domain.AssetProfile{
			Symbol: symbol, Class: domain.ClassUnknown, NativeCurrency: domain.USD,
			Settlement: domain.Settle24H, Sensitivities: betas{}, Resolution: domain.ResolvedFallback,
		}
	}
	p.Sensitivities = copyBetas(p.Sensitivities)
	p.Resolution = domain.ResolvedCatalog
	return p
}

func (f fakeSource) Scenarios() []domain.Scenario { return f.scenarios }

func (f fakeSource) Antidotes() []domain.AntidoteDef { return f.antidotes }

func newFakeSource() fakeSource {
	asset := func(symbol string, b betas, antidote bool) domain.AssetProfile {
		return domain.AssetProfile{
			Symbol: symbol, Name: symbol, Class: domain.ClassCEDEAR, NativeCurrency: domain.USD,
			Settlement: domain.Settle24H, LiquidityScore: 0.9, Sensitivities: b, IsAntidote: antidote,
		}
	}
	tech := betas{domain.FactorUSTech: 1, domain.FactorFXCCL: 0}
	return fakeSource{
		scenarios: []domain.Scenario{{ID: "crash", Name: "Crash", Shocks: betas{domain.FactorUSTech: -0.2}}},
		antidotes: []domain.AntidoteDef{{Symbol: "HEDGE", Hedges: []domain.RiskFactor{domain.FactorUSTech}, MinLiquidityScore: 0.5}},
		assets: map[string]domain.AssetProfile{
			"A": asset("A", tech, false), "B": asset("B", tech, false),
			"C": asset("C", tech, false), "D": asset("D", tech, false),
			"HEDGE": asset("HEDGE", betas{domain.FactorUSTech: -1, domain.FactorFXCCL: 0}, true),
		},
	}
}

func fourEqualPositions(t *testing.T) domain.Portfolio {
	t.Helper()
	var positions []domain.Position
	for _, s := range []string{"A", "B", "C", "D"} {
		positions = append(positions, domain.Position{
			Symbol: s, Quantity: decimal.NewFromInt(10), MarketValue: decimal.NewFromInt(1000), Currency: domain.USD,
		})
	}
	p, err := domain.NewPortfolio(domain.RawPortfolio{Positions: positions, FXRateCCL: decimal.NewFromInt(1000)})
	if err != nil {
		t.Fatalf("NewPortfolio: %v", err)
	}
	return p
}

// Four equal positions, all on US_TECH, are one bet: factor HHI 1 and the alert
// fires. Moving two of them to US_BROAD splits the exposure in half, so factor
// HHI is 0.5 (below the 0.55 alert threshold) and the crash costs half as much.
// The hedge for each case is sized by hand: with V0 = 4000 and a target of -8%,
// an antidote that returns +0.2 needs C such that (dV + 0.2 C) / (4000 + C) =
// -0.08, which is C = 480 / 0.28 = 1714.29 for dV = -800 and C = 80 / 0.28 =
// 285.71 for dV = -400.
func TestImpactOnAHandComputedPortfolio(t *testing.T) {
	t.Parallel()
	entries := []Entry{
		{Symbol: "C", Proposed: betas{domain.FactorUSBroad: 1, domain.FactorUSTech: 0, domain.FactorFXCCL: 0}},
		{Symbol: "D", Proposed: betas{domain.FactorUSBroad: 1, domain.FactorUSTech: 0, domain.FactorFXCCL: 0}},
	}
	got, err := Impact(context.Background(), newFakeSource(), entries, []NamedPortfolio{{Name: "four", Portfolio: fourEqualPositions(t)}})
	if err != nil {
		t.Fatalf("Impact: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("Impact gave %d results; want 1", len(got))
	}
	r := got[0]
	check := func(name string, got, want float64) {
		t.Helper()
		if math.Abs(got-want) > 1e-4 {
			t.Errorf("%s = %v; want %v", name, got, want)
		}
	}
	check("before worst drawdown", r.Before.WorstDrawdown, -0.2)
	check("before HHI factor", r.Before.HHIFactor, 1)
	check("before FDI", r.Before.FDI, 0.75)
	check("after worst drawdown", r.After.WorstDrawdown, -0.1)
	check("after HHI factor", r.After.HHIFactor, 0.5)
	check("after FDI", r.After.FDI, 0.25)
	if !r.Before.FalseDiversification || r.After.FalseDiversification || !r.AlertFlipped() {
		t.Errorf("alert before %v, after %v, flipped %v; want true, false, true",
			r.Before.FalseDiversification, r.After.FalseDiversification, r.AlertFlipped())
	}
	if r.WorstChanged() {
		t.Errorf("worst scenario changed from %s to %s; there is only one", r.Before.WorstScenarioID, r.After.WorstScenarioID)
	}
	if len(r.Scenarios) != 1 || r.Scenarios[0].ID != "crash" ||
		math.Abs(r.Scenarios[0].Before+0.2) > 1e-4 || math.Abs(r.Scenarios[0].After+0.1) > 1e-4 {
		t.Errorf("Scenarios = %+v; want crash -0.2 then -0.1", r.Scenarios)
	}
	if r.Before.Hedge.Status != domain.StatusProposals || r.Before.Hedge.TopAmountUSD != "1714.29" {
		t.Errorf("before hedge = %+v; want PROPOSALS with 1714.29", r.Before.Hedge)
	}
	if r.After.Hedge.Status != domain.StatusProposals || r.After.Hedge.TopAmountUSD != "285.71" {
		t.Errorf("after hedge = %+v; want PROPOSALS with 285.71", r.After.Hedge)
	}
	if r.TopAntidoteChanged() {
		t.Errorf("top antidote changed: %v then %v", r.Before.Hedge.Antidotes, r.After.Hedge.Antidotes)
	}
}

// Bug it catches: the overlay or the ordering changing a result when the
// proposal changes nothing. With no entries, and with an entry that repeats the
// catalog betas, every fixture must come out the same before and after.
func TestImpactOfAnUnchangedProposalIsZero(t *testing.T) {
	t.Parallel()
	cat, err := catalog.Load()
	if err != nil {
		t.Fatalf("catalog.Load: %v", err)
	}
	var portfolios []NamedPortfolio
	for _, name := range fixtures.Names() {
		raw, ok := fixtures.Get(name)
		if !ok {
			t.Fatalf("fixture %q missing", name)
		}
		p, err := domain.NewPortfolio(raw)
		if err != nil {
			t.Fatalf("NewPortfolio(%s): %v", name, err)
		}
		portfolios = append(portfolios, NamedPortfolio{Name: name, Portfolio: p})
	}
	same := []Entry{{Symbol: "NVDA", Proposed: cat.Resolve("NVDA").Sensitivities}}
	for _, entries := range [][]Entry{nil, same} {
		got, err := Impact(context.Background(), cat, entries, portfolios)
		if err != nil {
			t.Fatalf("Impact: %v", err)
		}
		if len(got) != len(portfolios) {
			t.Fatalf("Impact gave %d results; want %d", len(got), len(portfolios))
		}
		for _, r := range got {
			if !reflect.DeepEqual(r.Before, r.After) {
				t.Errorf("%s: before %+v differs from after %+v", r.Name, r.Before, r.After)
			}
			for _, s := range r.Scenarios {
				if s.Before != s.After {
					t.Errorf("%s: scenario %s moved from %v to %v", r.Name, s.ID, s.Before, s.After)
				}
			}
		}
	}
}

// The alert on tech-heavy is the case the calibration is most likely to break,
// so the real data must show it today.
func TestImpactSeesTheAlertOnTechHeavy(t *testing.T) {
	t.Parallel()
	cat, err := catalog.Load()
	if err != nil {
		t.Fatalf("catalog.Load: %v", err)
	}
	raw, _ := fixtures.Get("tech-heavy")
	p, err := domain.NewPortfolio(raw)
	if err != nil {
		t.Fatalf("NewPortfolio: %v", err)
	}
	got, err := Impact(context.Background(), cat, nil, []NamedPortfolio{{Name: "tech-heavy", Portfolio: p}})
	if err != nil {
		t.Fatalf("Impact: %v", err)
	}
	if !got[0].Before.FalseDiversification || got[0].Before.DominantFactor != domain.FactorUSTech {
		t.Errorf("tech-heavy before = %+v; want the alert on US_TECH", got[0].Before)
	}
}

func TestImpactStopsWhenTheContextEnds(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	got, err := Impact(ctx, newFakeSource(), nil, []NamedPortfolio{{Name: "four", Portfolio: fourEqualPositions(t)}})
	if err == nil || got != nil {
		t.Errorf("Impact with a cancelled context = %v, %v; want an error and no result", got, err)
	}
}

func TestImpactIsSortedStableAndHasNoNulls(t *testing.T) {
	t.Parallel()
	ports := []NamedPortfolio{
		{Name: "zeta", Portfolio: fourEqualPositions(t)},
		{Name: "alpha", Portfolio: fourEqualPositions(t)},
	}
	a, err := Impact(context.Background(), newFakeSource(), nil, ports)
	if err != nil {
		t.Fatalf("Impact: %v", err)
	}
	b, err := Impact(context.Background(), newFakeSource(), nil, ports)
	if err != nil {
		t.Fatalf("Impact: %v", err)
	}
	if !reflect.DeepEqual(a, b) {
		t.Error("two runs differ")
	}
	if a[0].Name != "alpha" || a[1].Name != "zeta" {
		t.Errorf("names = %s, %s; want alpha, zeta", a[0].Name, a[1].Name)
	}
	raw, err := json.Marshal(a)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if strings.Contains(string(raw), "null") {
		t.Errorf("impact JSON has a null: %s", raw)
	}
}

// Bug it catches: sizing the hedge with the catalog betas of the antidote when
// the proposal changes them. Halving the antidote's beta to -0.5 makes it
// return +0.1, so for dV = -800: (-800 + 0.1 C) / (4000 + C) = -0.08 gives
// C = 480 / 0.18 = 2666.67, against 1714.29 with the catalog beta.
func TestImpactUsesProposedBetasForTheAntidote(t *testing.T) {
	t.Parallel()
	entries := []Entry{{Symbol: "HEDGE", Proposed: betas{domain.FactorUSTech: -0.5, domain.FactorFXCCL: 0}}}
	got, err := Impact(context.Background(), newFakeSource(), entries, []NamedPortfolio{{Name: "four", Portfolio: fourEqualPositions(t)}})
	if err != nil {
		t.Fatalf("Impact: %v", err)
	}
	if got[0].Before.Hedge.TopAmountUSD != "1714.29" || got[0].After.Hedge.TopAmountUSD != "2666.67" {
		t.Errorf("hedge amounts = %s then %s; want 1714.29 then 2666.67",
			got[0].Before.Hedge.TopAmountUSD, got[0].After.Hedge.TopAmountUSD)
	}
}

// Bug it catches: always reading the first scenario as the worst. A second
// scenario shocks US_BROAD by -0.30. Before, nothing is on US_BROAD, so it costs
// 0 and the crash (-0.20) is the worst. After, half the portfolio is on it, so
// it costs -0.15, which is worse than the crash at -0.10.
func TestImpactFollowsTheWorstScenario(t *testing.T) {
	t.Parallel()
	src := newFakeSource()
	src.scenarios = append(src.scenarios, domain.Scenario{ID: "other", Name: "Other", Shocks: betas{domain.FactorUSBroad: -0.3}})
	// Mild scenarios that never win, so the deltas have enough items for a map
	// order to show.
	for _, id := range []string{"mild4", "mild3", "mild2", "mild1"} {
		src.scenarios = append(src.scenarios, domain.Scenario{ID: id, Name: id, Shocks: betas{domain.FactorUSBroad: -0.01}})
	}
	entries := []Entry{
		{Symbol: "C", Proposed: betas{domain.FactorUSBroad: 1, domain.FactorFXCCL: 0}},
		{Symbol: "D", Proposed: betas{domain.FactorUSBroad: 1, domain.FactorFXCCL: 0}},
	}
	got, err := Impact(context.Background(), src, entries, []NamedPortfolio{{Name: "four", Portfolio: fourEqualPositions(t)}})
	if err != nil {
		t.Fatalf("Impact: %v", err)
	}
	r := got[0]
	if r.Before.WorstScenarioID != "crash" || r.After.WorstScenarioID != "other" || !r.WorstChanged() {
		t.Errorf("worst = %s then %s; want crash then other", r.Before.WorstScenarioID, r.After.WorstScenarioID)
	}
	if math.Abs(r.After.WorstDrawdown+0.15) > 1e-4 {
		t.Errorf("after worst drawdown = %v; want -0.15", r.After.WorstDrawdown)
	}
	var ids []string
	for _, s := range r.Scenarios {
		ids = append(ids, s.ID)
	}
	if want := []string{"crash", "mild1", "mild2", "mild3", "mild4", "other"}; !slices.Equal(ids, want) {
		t.Errorf("scenario IDs = %v; want %v", ids, want)
	}
}

// Bug it catches: a hedge with no proposals serialized as null.
func TestImpactWithNoAntidotesHasNoNulls(t *testing.T) {
	t.Parallel()
	src := newFakeSource()
	src.antidotes = nil
	got, err := Impact(context.Background(), src, nil, []NamedPortfolio{{Name: "four", Portfolio: fourEqualPositions(t)}})
	if err != nil {
		t.Fatalf("Impact: %v", err)
	}
	h := got[0].Before.Hedge
	if h.Status == domain.StatusProposals || len(h.Antidotes) != 0 || h.Antidotes == nil || h.TopAmountUSD != "" {
		t.Errorf("hedge = %+v; want no proposals and a non-nil empty list", h)
	}
	raw, err := json.Marshal(got)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if strings.Contains(string(raw), "null") {
		t.Errorf("impact JSON has a null: %s", raw)
	}
}

// Bug it catches: skipping a portfolio whose proposed run fails, which would
// leave it out of the report without a word.
func TestImpactFailsWhenTheProposedRunFails(t *testing.T) {
	t.Parallel()
	entries := []Entry{{Symbol: "A", Proposed: betas{domain.FactorUSTech: math.NaN()}}}
	got, err := Impact(context.Background(), newFakeSource(), entries, []NamedPortfolio{{Name: "four", Portfolio: fourEqualPositions(t)}})
	if err == nil || got != nil {
		t.Errorf("Impact with a NaN beta = %v, %v; want an error and no result", got, err)
	}
}

func TestFixtureImpactComparisons(t *testing.T) {
	t.Parallel()
	snap := func(worst string, alert bool, status domain.Status, antidotes ...string) Snapshot {
		return Snapshot{WorstScenarioID: worst, FalseDiversification: alert, Hedge: Hedge{Status: status, Antidotes: antidotes}}
	}
	tests := []struct {
		name                         string
		before, after                Snapshot
		alert, worst, antidoteChange bool
	}{
		{name: "nothing changes", before: snap("a", true, domain.StatusProposals, "GLD"), after: snap("a", true, domain.StatusProposals, "GLD")},
		{name: "alert goes off", before: snap("a", true, domain.StatusProposals, "GLD"), after: snap("a", false, domain.StatusProposals, "GLD"), alert: true},
		{name: "another scenario is worst", before: snap("a", false, domain.StatusProposals, "GLD"), after: snap("b", false, domain.StatusProposals, "GLD"), worst: true},
		{name: "best antidote changes", before: snap("a", false, domain.StatusProposals, "GLD", "SPY"), after: snap("a", false, domain.StatusProposals, "SPY", "GLD"), antidoteChange: true},
		{name: "second antidote changes only", before: snap("a", false, domain.StatusProposals, "GLD", "SPY"), after: snap("a", false, domain.StatusProposals, "GLD", "XLE")},
		{name: "status changes with no antidotes", before: snap("a", false, domain.StatusNoHedgeNeeded), after: snap("a", false, domain.StatusNoViableAntidote), antidoteChange: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := FixtureImpact{Before: tt.before, After: tt.after}
			if f.AlertFlipped() != tt.alert || f.WorstChanged() != tt.worst || f.TopAntidoteChanged() != tt.antidoteChange {
				t.Errorf("alert %v worst %v antidote %v; want %v %v %v",
					f.AlertFlipped(), f.WorstChanged(), f.TopAntidoteChanged(), tt.alert, tt.worst, tt.antidoteChange)
			}
		})
	}
}
