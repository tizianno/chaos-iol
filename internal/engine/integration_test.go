package engine

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/tizianno/chaos-iol/internal/adapters/fixtures"
	"github.com/tizianno/chaos-iol/internal/catalog"
	"github.com/tizianno/chaos-iol/internal/domain"
)

// runFixture runs a synthetic fixture through the real catalog and the real
// scenarios. Nothing here is faked, so a change in the data that breaks the
// demo shows up here.
func runFixture(t *testing.T, name string) domain.AttackResult {
	t.Helper()
	c, err := catalog.Load()
	if err != nil {
		t.Fatalf("catalog.Load() error = %v; want nil", err)
	}
	raw, ok := fixtures.Get(name)
	if !ok {
		t.Fatalf("fixtures.Get(%q) ok = false; want the fixture", name)
	}
	p, err := domain.NewPortfolio(raw)
	if err != nil {
		t.Fatalf("NewPortfolio(%s) error = %v; want nil", name, err)
	}
	got, err := New(c.Scenarios(), c, 5*time.Second, 4, nil).Run(context.Background(), p, domain.AttackRequest{})
	if err != nil {
		t.Fatalf("Run(%s) error = %v; want nil", name, err)
	}
	return got
}

// The demo depends on this: six tech tickers look diversified and are not.
func TestRun_TechHeavyFixtureRaisesTheAlert(t *testing.T) {
	t.Parallel()

	got := runFixture(t, "tech-heavy")
	if !got.SPOF.FalseDiversification {
		t.Errorf("Run(tech-heavy) alert = false (HHI ticker %v, HHI factor %v); want true", got.SPOF.HHITicker, got.SPOF.HHIFactor)
	}
	if got.WorstScenarioID != "us_tech_crash" || got.SPOF.DominantFactor != domain.FactorUSTech {
		t.Errorf("Run(tech-heavy) worst %q, dominant %q; want us_tech_crash and US_TECH", got.WorstScenarioID, got.SPOF.DominantFactor)
	}
	if len(got.SPOF.CollapsingSymbols) != 6 {
		t.Errorf("Run(tech-heavy) collapsing symbols = %v; want the 6 tech tickers", got.SPOF.CollapsingSymbols)
	}
}

// Three tickers never raise the alert, even if all of them depend on one factor.
// The factor concentration is as high as in tech-heavy, but with 3 tickers the
// ticker HHI is at least 1/3, above the 0.30 limit, so the ticker rule alone
// keeps the alert off. The minimum of 4 tickers is the same limit seen from
// the other side.
func TestRun_ThreeTickersNeverRaiseTheAlert(t *testing.T) {
	t.Parallel()

	c, err := catalog.Load()
	if err != nil {
		t.Fatalf("catalog.Load() error = %v; want nil", err)
	}
	var positions []domain.Position
	for _, s := range []string{"NVDA", "AAPL", "MSFT"} {
		positions = append(positions, domain.Position{Symbol: s, Quantity: dec("10"), MarketValue: dec("3000"), Currency: domain.USD})
	}
	p, err := domain.NewPortfolio(domain.RawPortfolio{Positions: positions, CashUSD: dec("500"), FXRateCCL: dec("1762")})
	if err != nil {
		t.Fatalf("NewPortfolio() error = %v; want nil", err)
	}
	got, err := New(c.Scenarios(), c, 5*time.Second, 4, nil).Run(context.Background(), p, domain.AttackRequest{})
	if err != nil {
		t.Fatalf("Run() error = %v; want nil", err)
	}
	if got.SPOF.HHIFactor <= FalseDivFactorMin {
		t.Fatalf("Run() HHI factor = %v; want it above %v so the test means something", got.SPOF.HHIFactor, FalseDivFactorMin)
	}
	if got.SPOF.FalseDiversification {
		t.Error("Run(3 tech tickers) alert = true; want false with fewer than 4 tickers")
	}
}

func TestRun_BalancedFixtureHasNoAlert(t *testing.T) {
	t.Parallel()

	if got := runFixture(t, "balanced"); got.SPOF.FalseDiversification {
		t.Errorf("Run(balanced) alert = true (HHI factor %v); want false", got.SPOF.HHIFactor)
	}
}

// A ticker the catalog does not know is valued as having no risk, so the user
// has to be told. The fixture has exactly one such ticker, at 23% of the
// invested value, above the 20% coverage limit, so the notice comes first.
func TestRun_UnknownTickerFixtureWarns(t *testing.T) {
	t.Parallel()

	got := runFixture(t, "unknown-ticker")
	if len(got.Warnings) != 2 {
		t.Fatalf("Run(unknown-ticker) warnings = %v; want the coverage notice and the MYTECH warning", got.Warnings)
	}
	if !strings.HasPrefix(got.Warnings[0], "23% of the invested value") {
		t.Errorf("Run(unknown-ticker) first warning = %q; want the coverage notice", got.Warnings[0])
	}
	if !strings.HasPrefix(got.Warnings[1], "MYTECH is not in the catalog") {
		t.Errorf("Run(unknown-ticker) second warning = %q; want the MYTECH warning", got.Warnings[1])
	}
}
