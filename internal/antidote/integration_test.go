package antidote

import (
	"context"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/tizianno/chaos-iol/internal/adapters/fixtures"
	"github.com/tizianno/chaos-iol/internal/catalog"
	"github.com/tizianno/chaos-iol/internal/domain"
	"github.com/tizianno/chaos-iol/internal/engine"
)

// realOptimizer wires the real catalog, engine, and antidote list, and returns
// a portfolio from a fixture. Nothing is faked, so a change in the data that
// breaks the demo shows up here.
func realOptimizer(t *testing.T, fixture string) (*Optimizer, domain.Portfolio, *catalog.Catalog) {
	t.Helper()
	raw, ok := fixtures.Get(fixture)
	if !ok {
		t.Fatalf("fixtures.Get(%q) ok = false; want the fixture", fixture)
	}
	return realOptimizerFor(t, raw)
}

// realOptimizerFor is realOptimizer for a portfolio the test builds itself.
func realOptimizerFor(t *testing.T, raw domain.RawPortfolio) (*Optimizer, domain.Portfolio, *catalog.Catalog) {
	t.Helper()
	c, err := catalog.Load()
	if err != nil {
		t.Fatalf("catalog.Load() error = %v; want nil", err)
	}
	p, err := domain.NewPortfolio(raw)
	if err != nil {
		t.Fatalf("NewPortfolio() error = %v; want nil", err)
	}
	eng := engine.New(c.Scenarios(), c, 5*time.Second, 4, nil)
	return New(eng, c, c.Antidotes(), nil), p, c
}

func findReal(t *testing.T, opt *Optimizer, p domain.Portfolio, mode domain.Mode, budget *decimal.Decimal) domain.AntidoteResult {
	t.Helper()
	got, err := opt.Find(context.Background(), p, domain.AntidoteRequest{
		BaseCurrency: domain.USD, Mode: mode, TargetMaxDrawdown: domain.DefaultTargetMaxDrawdown, MaxBudgetUSD: budget})
	if err != nil {
		t.Fatalf("Find(%s) error = %v; want nil", mode, err)
	}
	return got
}

// The demo: six tech tickers lose 19.00% in a tech crash. Gold, paid with new
// money, brings the crash to -8%. The proposals that were meant to hedge the
// peso never get through: at the size needed they break the devaluation
// scenario.
func TestFind_TechHeavyWithRealData(t *testing.T) {
	t.Parallel()

	opt, p, _ := realOptimizer(t, "tech-heavy")
	got := findReal(t, opt, p, domain.ModeCashInjection, nil)
	if got.Status != domain.StatusProposals || len(got.Proposals) == 0 {
		t.Fatalf("Find(tech-heavy) = %s, %d proposals; want PROPOSALS", got.Status, len(got.Proposals))
	}
	first := got.Proposals[0]
	if first.Antidote != "GLD" || first.Partial || first.TargetScenarioID != "us_tech_crash" {
		t.Errorf("Find(tech-heavy) first = %s partial %v target %s; want a complete GLD hedge for us_tech_crash", first.Antidote, first.Partial, first.TargetScenarioID)
	}
	for _, row := range first.Matrix {
		if row.ScenarioID == "us_tech_crash" && math.Abs(row.DrawdownAfter-domain.DefaultTargetMaxDrawdown) > 1e-6 {
			t.Errorf("GLD brings us_tech_crash to %v; want %v", row.DrawdownAfter, domain.DefaultTargetMaxDrawdown)
		}
	}

	// Look past the top 3: the peso instruments must be turned down by the guard.
	scenario := opt.engine.Scenarios()
	before, err := opt.engine.Evaluate(p, nil)
	if err != nil {
		t.Fatalf("Evaluate() error = %v; want nil", err)
	}
	worst := before.Worst()
	for _, symbol := range []string{"S29E7", "PRCPPEB"} {
		hs, tl, err := opt.hedgesFor(p, domain.AntidoteRequest{BaseCurrency: domain.USD, Mode: domain.ModeCashInjection,
			TargetMaxDrawdown: domain.DefaultTargetMaxDrawdown}, before, worst, scenario[worst], cand(symbol))
		if err != nil {
			t.Fatalf("hedgesFor(%s) error = %v; want nil", symbol, err)
		}
		if len(hs) != 0 || tl.hurtsAnother == 0 {
			t.Errorf("hedgesFor(%s) = %d hedges, tally %+v; want none, stopped by the guard", symbol, len(hs), tl)
		}
	}
}

// No swap reaches the target (the 50% cap), so the one that improves the most
// goes first. Swapping a little idle cash into gold would be a cosmetic #1.
func TestFind_TechHeavySwapRanksTheBiggestImprovementFirst(t *testing.T) {
	t.Parallel()

	opt, p, _ := realOptimizer(t, "tech-heavy")
	got := findReal(t, opt, p, domain.ModeZeroCashSwap, nil)
	if got.Status != domain.StatusProposals || len(got.Proposals) < 2 {
		t.Fatalf("Find(swap) = %s, %d proposals; want at least 2 proposals", got.Status, len(got.Proposals))
	}
	gain := func(pr domain.Proposal) float64 {
		for _, row := range pr.Matrix {
			if row.ScenarioID == pr.TargetScenarioID {
				return row.DrawdownAfter - row.DrawdownBefore
			}
		}
		t.Fatalf("proposal %s has no matrix row for %s", pr.Antidote, pr.TargetScenarioID)
		return 0
	}
	if got.Proposals[0].SourceKind != domain.SourcePosition {
		t.Errorf("Find(swap) first source = %s %s; want a position, which improves the most", got.Proposals[0].SourceKind, got.Proposals[0].SourceSymbol)
	}
	for i := 1; i < len(got.Proposals); i++ {
		if got.Proposals[i].Partial && gain(got.Proposals[i]) > gain(got.Proposals[0])+1e-9 {
			t.Errorf("proposal #%d improves %v, more than #1 with %v; want partial proposals ordered by improvement", i+1, gain(got.Proposals[i]), gain(got.Proposals[0]))
		}
	}
}

// A budget of 5000 caps the hedge, so it cannot reach the target and says so.
func TestFind_BudgetMakesTheHedgePartial(t *testing.T) {
	t.Parallel()

	opt, p, _ := realOptimizer(t, "tech-heavy")
	budget := decimal.NewFromInt(5000)
	got := findReal(t, opt, p, domain.ModeCashInjection, &budget)
	if got.Status != domain.StatusProposals {
		t.Fatalf("Find(budget 5000) = %s; want PROPOSALS", got.Status)
	}
	for _, pr := range got.Proposals {
		if !pr.Partial || pr.AmountUSD.GreaterThan(budget) {
			t.Errorf("%s: partial %v, amount %s; want a partial hedge within the 5000 budget", pr.Antidote, pr.Partial, pr.AmountUSD)
		}
	}
}

func TestFind_BalancedNeedsNoHedge(t *testing.T) {
	t.Parallel()

	opt, p, _ := realOptimizer(t, "balanced")
	for _, mode := range []domain.Mode{domain.ModeCashInjection, domain.ModeZeroCashSwap} {
		if got := findReal(t, opt, p, mode, nil); got.Status != domain.StatusNoHedgeNeeded {
			t.Errorf("Find(balanced, %s) = %s; want NO_HEDGE_NEEDED", mode, got.Status)
		}
	}
}

// What must hold for any fixture and any mode, whatever the data says: a hedge
// improves the worst scenario, never leaves anything below the old worst
// drawdown, is never an asset the catalog does not know, never spends more
// than its budget, and sells only whole units that the portfolio holds.
func TestFind_InvariantsOnEveryFixture(t *testing.T) {
	t.Parallel()

	budget := decimal.NewFromInt(20000)
	for _, name := range fixtures.Names() {
		for _, mode := range []domain.Mode{domain.ModeCashInjection, domain.ModeZeroCashSwap} {
			opt, p, c := realOptimizer(t, name)
			got := findReal(t, opt, p, mode, &budget)
			held := make(map[string]decimal.Decimal, len(p.Positions))
			for _, pos := range p.Positions {
				held[pos.Symbol] = pos.Quantity
			}
			for _, pr := range got.Proposals {
				label := name + "/" + string(mode) + "/" + pr.Antidote
				if c.Resolve(pr.Antidote).Resolution != domain.ResolvedCatalog {
					t.Errorf("%s: the antidote is not a catalog asset", label)
				}
				if pr.AmountUSD.GreaterThan(budget) {
					t.Errorf("%s: amount %s is above the budget %s", label, pr.AmountUSD, budget)
				}
				var before float64
				lowest := 1.0
				for _, row := range pr.Matrix {
					lowest = min(lowest, row.DrawdownAfter)
					if row.ScenarioID == pr.TargetScenarioID {
						before = row.DrawdownBefore
						if !(row.DrawdownAfter > row.DrawdownBefore) {
							t.Errorf("%s: the worst scenario goes from %v to %v", label, row.DrawdownBefore, row.DrawdownAfter)
						}
					}
				}
				if lowest < before {
					t.Errorf("%s: a scenario ends at %v, below the old worst %v", label, lowest, before)
				}
				if pr.SourceKind == domain.SourcePosition {
					if !pr.SellQuantity.IsInteger() || !pr.SellQuantity.IsPositive() || pr.SellQuantity.GreaterThan(held[pr.SourceSymbol]) {
						t.Errorf("%s: sells %s units of %s, which holds %s", label, pr.SellQuantity, pr.SourceSymbol, held[pr.SourceSymbol])
					}
				}
			}
		}
	}
}

// Bug it catches: a portfolio of assets the catalog does not know has no
// measured risk, so it always met the target and was told "no hedge needed"
// with no hint that nothing was measured.
func TestFind_NoHedgeNeededWarnsWhenMostOfTheInvestmentIsUnmeasured(t *testing.T) {
	t.Parallel()

	unknown := domain.RawPortfolio{
		Positions: []domain.Position{{Symbol: "ZZZUNKNOWN", Quantity: decimal.NewFromInt(1), MarketValue: decimal.NewFromInt(500), Currency: domain.USD}},
		CashUSD:   decimal.NewFromInt(10000),
		FXRateCCL: decimal.NewFromInt(1800),
	}
	opt, p, _ := realOptimizerFor(t, unknown)
	got := findReal(t, opt, p, domain.ModeCashInjection, nil)
	if got.Status != domain.StatusNoHedgeNeeded || !strings.Contains(got.Reason, "Warning: 100% of the invested value") {
		t.Errorf("Find(unknown asset) = %s, %q; want NO_HEDGE_NEEDED with the coverage warning", got.Status, got.Reason)
	}

	// A portfolio the catalog knows gets no warning.
	opt, p, _ = realOptimizer(t, "balanced")
	got = findReal(t, opt, p, domain.ModeCashInjection, nil)
	if got.Status != domain.StatusNoHedgeNeeded || strings.Contains(got.Reason, "Warning") {
		t.Errorf("Find(balanced) = %s, %q; want NO_HEDGE_NEEDED with no warning", got.Status, got.Reason)
	}
}

// The numbers of the README, computed by hand on the tech-heavy fixture
// (V0 = 10000, tau = -0.08). In us_tech_crash (US_TECH -18%, US_BROAD -9%,
// COMMODITIES +3%) the six tickers lose 1900.26 (see the engine test), GLD
// returns 0.2 * 0.03 + 0.05 * (-0.09) = +0.0015, and NVDA returns
// 1.45 * (-0.18) + 0.25 * (-0.09) = -0.2835.
//
// CASH_INJECTION: (-1900.26 + 0.0015 C) / (10000 + C) = -0.08 gives
// C = (1900.26 - 800) / (0.08 + 0.0015) = 1100.26 / 0.0815 = 13500.1227.
//
// ZERO_CASH_SWAP: the cap is 50% of NVDA, 1000 or 5 of its 10 units. Selling
// them for GLD gains 1000 * (0.2835 + 0.0015) = 285, so the loss goes from
// 1900.26 to 1615.26: -0.161526, and the swap is partial.
func TestFind_TechHeavyReadmeNumbersByHand(t *testing.T) {
	t.Parallel()

	opt, p, _ := realOptimizer(t, "tech-heavy")
	injection := findReal(t, opt, p, domain.ModeCashInjection, nil)
	if len(injection.Proposals) == 0 || injection.Proposals[0].Antidote != "GLD" {
		t.Fatalf("Find(injection) = %+v; want GLD first", injection.Proposals)
	}
	amount, _ := injection.Proposals[0].AmountUSD.Float64()
	if math.Abs(amount-13500.1227) > 0.01 {
		t.Errorf("GLD capital = %v; want 13500.12, hand-computed 1100.26 / 0.0815", injection.Proposals[0].AmountUSD)
	}

	swap := findReal(t, opt, p, domain.ModeZeroCashSwap, nil)
	if len(swap.Proposals) == 0 {
		t.Fatal("Find(swap) has no proposals")
	}
	first := swap.Proposals[0]
	if first.Antidote != "GLD" || first.SourceSymbol != "NVDA" || !first.Partial || !first.SellQuantity.Equal(decimal.NewFromInt(5)) {
		t.Errorf("Find(swap) first = %s from %s, partial %v, sells %s; want a partial swap of 5 NVDA into GLD", first.Antidote, first.SourceSymbol, first.Partial, first.SellQuantity)
	}
	for _, row := range first.Matrix {
		if row.ScenarioID == first.TargetScenarioID && math.Abs(row.DrawdownAfter-(-0.161526)) > 1e-6 {
			t.Errorf("swap brings %s to %v; want -0.161526, hand-computed", row.ScenarioID, row.DrawdownAfter)
		}
	}
}
