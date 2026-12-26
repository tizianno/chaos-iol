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

// realReturnUSD is the dollar return of one catalog asset in a scenario, with the
// real catalog.
func realReturnUSD(t *testing.T, symbol string, s domain.Scenario) float64 {
	t.Helper()
	c, err := catalog.Load()
	if err != nil {
		t.Fatalf("catalog.Load() error = %v; want nil", err)
	}
	got, err := New(c.Scenarios(), c, 5*time.Second, 1, nil).ReturnUSD(symbol, s)
	if err != nil {
		t.Fatalf("ReturnUSD(%s, %s) error = %v; want nil", symbol, s.ID, err)
	}
	return got
}

func realScenario(t *testing.T, id string) domain.Scenario {
	t.Helper()
	c, err := catalog.Load()
	if err != nil {
		t.Fatalf("catalog.Load() error = %v; want nil", err)
	}
	for _, s := range c.Scenarios() {
		if s.ID == id {
			return s
		}
	}
	t.Fatalf("scenario %q is not in the catalog", id)
	return domain.Scenario{}
}

// YPFD is a peso share whose price follows the CCL one for one (FX_CCL beta
// 1.0), so a devaluation alone leaves its dollar value where it was:
// (1 + 1.0 * 0.25) / 1.25 - 1 = 0. The first regression gave 1.15, which would
// show +3.0% here ((1 + 1.15 * 0.25) / 1.25 - 1) and is not a gain the data
// supports: its standard error was 0.09.
func TestReturnUSD_YPFDGainsNothingFromADevaluationAlone(t *testing.T) {
	t.Parallel()
	devaluation := domain.Scenario{ID: "fx_only", Name: "CCL jump only", Shocks: map[domain.RiskFactor]float64{domain.FactorFXCCL: 0.25}}
	if got := realReturnUSD(t, "YPFD", devaluation); !near(got, 0) {
		t.Errorf("ReturnUSD(YPFD, CCL +25%% alone) = %v; want 0", got)
	}
}

// Hand-computed in the real fx_jump_25 scenario (CCL +25%, AR_SOVEREIGN -10%,
// ARS_RATES -4%): native return 1.46 * -0.10 = -0.146. In pesos, -0.146 +
// 1.0 * 0.25 = 0.104. In dollars, 1.104 / 1.25 - 1 = -0.1168.
func TestReturnUSD_YPFDInTheCCLJump(t *testing.T) {
	t.Parallel()
	if got, want := realReturnUSD(t, "YPFD", realScenario(t, "fx_jump_25")), -0.1168; !near(got, want) {
		t.Errorf("ReturnUSD(YPFD, fx_jump_25) = %v; want %v", got, want)
	}
}

// QQQ is the proxy of US_TECH, so in the tech sell-off it falls exactly as much
// as the factor, -18%, and not 1.5 points more through a broad-market beta.
func TestReturnUSD_QQQFollowsUSTechAndNothingElse(t *testing.T) {
	t.Parallel()
	if got, want := realReturnUSD(t, "QQQ", realScenario(t, "us_tech_crash")), -0.18; !near(got, want) {
		t.Errorf("ReturnUSD(QQQ, us_tech_crash) = %v; want %v", got, want)
	}
}

// Hand-computed on the tech-heavy fixture in us_tech_crash (US_TECH -18%,
// US_BROAD -9%): each ticker loses value * (beta_tech * 0.18 + beta_broad * 0.09).
//
//	NVDA  2000 * (1.45 * 0.18 + 0.25 * 0.09) = 567.00
//	AAPL  1800 * (1.05 * 0.18 + 0.28 * 0.09) = 385.56
//	MSFT  1800 * (0.67 * 0.18 + 0.18 * 0.09) = 246.24
//	AMZN  1500 * (0.97 * 0.18 + 0.20 * 0.09) = 288.90
//	GOOGL 1200 * (0.79 * 0.18 + 0.18 * 0.09) = 190.08
//	META  1200 * (0.95 * 0.18 + 0.16 * 0.09) = 222.48
//
// The total is 1900.26 on a portfolio of 10000: -19.0026%. This is the number the
// README shows for the demo.
func TestRun_TechHeavyWorstScenarioByHand(t *testing.T) {
	t.Parallel()
	got := runFixture(t, "tech-heavy")
	worst := got.Scenarios[0]
	if worst.ID != "us_tech_crash" || worst.ImpactUSD.StringFixed(2) != "-1900.26" || !near(worst.DrawdownUSD, -0.190026) {
		t.Errorf("Run(tech-heavy) worst = %s, %s USD, %v; want us_tech_crash, -1900.26 USD, -0.190026", worst.ID, worst.ImpactUSD.StringFixed(2), worst.DrawdownUSD)
	}
}
