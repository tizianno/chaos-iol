package engine

import (
	"errors"
	"testing"

	"github.com/shopspring/decimal"

	"github.com/tizianno/chaos-iol/internal/domain"
)

// testBook builds a book from holdings and sums its totals.
func testBook(holdings ...holding) book {
	b := book{holdings: holdings}
	for _, h := range holdings {
		b.totalUSD = b.totalUSD.Add(h.valueUSD)
		b.totalARS = b.totalARS.Add(h.valueARS)
	}
	return b
}

func line(symbol string, native domain.Currency, usd, ars string, betas map[domain.RiskFactor]float64) holding {
	return holding{
		symbol:   symbol,
		profile:  domain.AssetProfile{Symbol: symbol, NativeCurrency: native, Sensitivities: betas},
		valueUSD: dec(usd),
		valueARS: dec(ars),
	}
}

// At 1250 ARS per USD: 100 USD of pesos loses 20, the dollar lines do not move
// in dollars, and in pesos the two dollar lines gain 25%.
func TestRunScenario_FXJump(t *testing.T) {
	t.Parallel()

	gld := map[domain.RiskFactor]float64{domain.FactorCommodities: 0.9, domain.FactorUSBroad: 0.05}
	b := testBook(
		line("CASH_ARS", domain.ARS, "100", "125000", nil),
		line("CASH_USD", domain.USD, "50", "62500", nil),
		line("GLD", domain.USD, "1000", "1250000", gld),
	)
	o, err := b.runScenario(domain.Scenario{ID: "fx_jump_25", Shocks: map[domain.RiskFactor]float64{domain.FactorFXCCL: 0.25}})
	if err != nil {
		t.Fatalf("runScenario() error = %v; want nil", err)
	}
	if got := domain.ToFloat(o.impactUSD); !near(got, -20) {
		t.Errorf("runScenario() impact USD = %v; want -20", got)
	}
	if got := domain.ToFloat(o.impactARS); !near(got, 328125) {
		t.Errorf("runScenario() impact ARS = %v; want 328125", got)
	}
	if want := -20.0 / 1150; !near(o.drawdownUSD, want) {
		t.Errorf("runScenario() drawdown USD = %v; want %v", o.drawdownUSD, want)
	}
}

// Worst scenario first, and equal drawdowns are ordered by ID so the worst one
// never depends on the input order.
func TestRankOutcomes(t *testing.T) {
	t.Parallel()

	outcomes := []outcome{
		{id: "b", drawdownUSD: -0.10},
		{id: "a", drawdownUSD: -0.10},
		{id: "c", drawdownUSD: -0.20},
		{id: "d", drawdownUSD: 0.05},
	}
	rankOutcomes(outcomes, domain.USD)
	var got string
	for _, o := range outcomes {
		got += o.id
	}
	if got != "cabd" {
		t.Errorf("rankOutcomes() order = %q; want %q", got, "cabd")
	}
}

// Shares are computed over the losing holdings only, so they add up to 1 and a
// holding that gains has no share.
func TestLossShares(t *testing.T) {
	t.Parallel()

	tech := func(usTech, usBroad float64) map[domain.RiskFactor]float64 {
		return map[domain.RiskFactor]float64{domain.FactorUSTech: usTech, domain.FactorUSBroad: usBroad}
	}
	gld := map[domain.RiskFactor]float64{domain.FactorCommodities: 0.9, domain.FactorUSBroad: 0.05}
	b := testBook(
		line("AAPL", domain.USD, "500", "625000", tech(1.05, 0.28)),
		line("GLD", domain.USD, "200", "250000", gld),
		line("NVDA", domain.USD, "1000", "1250000", tech(1.45, 0.25)),
	)
	crash := domain.Scenario{ID: "us_tech_crash", Shocks: map[domain.RiskFactor]float64{
		domain.FactorUSTech: -0.18, domain.FactorUSBroad: -0.09, domain.FactorCommodities: 0.03,
	}}
	o, err := b.runScenario(crash)
	if err != nil {
		t.Fatalf("runScenario() error = %v; want nil", err)
	}
	// Losses by hand: AAPL 500 * -0.2142 = -107.1, NVDA 1000 * -0.2835 = -283.5.
	shares := lossShares(o, domain.USD)
	want := []float64{107.1 / 390.6, 0, 283.5 / 390.6}
	for i := range want {
		if !near(shares[i], want[i]) {
			t.Errorf("lossShares()[%d] = %v; want %v", i, shares[i], want[i])
		}
	}
}

func TestLossShares_NothingLoses(t *testing.T) {
	t.Parallel()

	o := outcome{holdingUSD: []decimal.Decimal{dec("5"), dec("0")}}
	for i, s := range lossShares(o, domain.USD) {
		if s != 0 {
			t.Errorf("lossShares()[%d] = %v; want 0 when nothing loses", i, s)
		}
	}
}

func TestSelectScenarios(t *testing.T) {
	t.Parallel()

	all := []domain.Scenario{{ID: "a"}, {ID: "b"}, {ID: "c"}}
	got, err := selectScenarios(all, nil)
	if err != nil || len(got) != 3 {
		t.Errorf("selectScenarios(nil) = %d scenarios, %v; want all 3", len(got), err)
	}
	got, err = selectScenarios(all, []string{"c", "a"})
	if err != nil || len(got) != 2 || got[0].ID != "c" {
		t.Errorf("selectScenarios([c a]) = %v, %v; want c then a", got, err)
	}
	if _, err = selectScenarios(all, []string{"a", "zzz"}); !errors.Is(err, domain.ErrUnknownScenario) {
		t.Errorf("selectScenarios(unknown) error = %v; want ErrUnknownScenario", err)
	}
}
