package antidote

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/tizianno/chaos-iol/internal/domain"
	"github.com/tizianno/chaos-iol/internal/engine"
)

// A small world to size hedges in, with numbers that can be checked by hand.
//
//	us_tech_crash: US_TECH -0.18 and COMMODITIES +0.03
//	fx_jump:       FX_CCL +0.50 (a bad devaluation)
//	NVDA 1000 USD (US_TECH 1.0), CASH_USD 500, CCL 1250, so V0 = 1500.
//	In the crash NVDA loses 180, so the drawdown is -0.12 and tau is -0.08.
//	GLD (COMMODITIES 0.9) returns 0.027 in the crash.
type world struct {
	opt    *Optimizer
	p      domain.Portfolio
	before engine.Evaluation
	worst  int
}

func newWorld(t *testing.T) world {
	t.Helper()
	resolver := mapResolver{
		"NVDA":               usdAsset(0.95, map[domain.RiskFactor]float64{domain.FactorUSTech: 1.0}),
		"GLD":                usdAsset(0.95, map[domain.RiskFactor]float64{domain.FactorCommodities: 0.9}),
		"PESO":               {Class: domain.ClassMoneyMarket, NativeCurrency: domain.ARS, LiquidityScore: 0.95},
		domain.SymbolCashUSD: {Class: domain.ClassCash, NativeCurrency: domain.USD, LiquidityScore: 1},
		domain.SymbolCashARS: {Class: domain.ClassCash, NativeCurrency: domain.ARS, LiquidityScore: 1},
	}
	scenarios := []domain.Scenario{
		{ID: "us_tech_crash", Name: "crash", Shocks: map[domain.RiskFactor]float64{domain.FactorUSTech: -0.18, domain.FactorCommodities: 0.03}},
		{ID: "fx_jump", Name: "fx", Shocks: map[domain.RiskFactor]float64{domain.FactorFXCCL: 0.50}},
	}
	eng := engine.New(scenarios, resolver, time.Second, 1, nil)
	p := domain.Portfolio{
		Positions: []domain.Position{{Symbol: "NVDA", Quantity: dec("10"), MarketValue: dec("1000"), Currency: domain.USD}},
		CashUSD:   dec("500"),
		FXRateCCL: dec("1250"),
	}
	before, err := eng.Evaluate(p, nil)
	if err != nil {
		t.Fatalf("Evaluate() error = %v; want nil", err)
	}
	if before.Scenarios[before.Worst()].ID != "us_tech_crash" {
		t.Fatalf("the worst scenario is %q; want us_tech_crash", before.Scenarios[before.Worst()].ID)
	}
	return world{opt: New(eng, resolver, nil, nil), p: p, before: before, worst: before.Worst()}
}

func (w world) assess(t *testing.T, antidote string, src source, amount decimal.Decimal, price *decimal.Decimal) (hedge, rejection) {
	t.Helper()
	ex, ok := execute(antidote, src, amount, price)
	if !ok {
		t.Fatalf("execute(%s, %s) ok = false; want a trade", antidote, amount)
	}
	h, rej, err := w.opt.assess(w.p, w.before, w.worst, -0.08, antidote, src, ex)
	if err != nil {
		t.Fatalf("assess() error = %v; want nil", err)
	}
	return h, rej
}

// The formula amount, 560.7476, brings the crash exactly to -0.08. With no
// quote it is kept as it is, so the hedge reaches tau and is not partial.
func TestAssess_ExactAmountReachesTau(t *testing.T) {
	t.Parallel()

	w := newWorld(t)
	h, rej := w.assess(t, "GLD", source{kind: domain.SourceNewMoney}, dec("560.7476635514019"), nil)
	if rej != accepted {
		t.Fatalf("assess() rejection = %v; want accepted", rej)
	}
	pr := h.proposal
	if pr.Partial || !h.reachesTau || !pr.QuantityRequiresQuote {
		t.Errorf("assess() partial %v, reaches tau %v, requires quote %v; want false, true, true", pr.Partial, h.reachesTau, pr.QuantityRequiresQuote)
	}
	// Pesos come from the exact amount (560.7476... * 1250), and each amount is
	// rounded on its own at the end, so 700934.58 and not 560.75 * 1250.
	if !pr.AmountUSD.Equal(dec("560.75")) || !pr.AmountARS.Equal(dec("700934.58")) {
		t.Errorf("assess() amounts = %s USD, %s ARS; want 560.75 and 700934.58", pr.AmountUSD, pr.AmountARS)
	}
	if !near(h.improvement, 0.04) {
		t.Errorf("assess() improvement = %v; want 0.04 (from -0.12 to -0.08)", h.improvement)
	}
	if pr.TargetScenarioID != "us_tech_crash" || len(pr.Matrix) != 2 || pr.Matrix[0].ScenarioID != "us_tech_crash" {
		t.Errorf("assess() target %q, matrix %+v; want us_tech_crash first", pr.TargetScenarioID, pr.Matrix)
	}
	if pr.SideEffects == nil || len(pr.SideEffects) != 0 {
		t.Errorf("assess() side effects = %v; want an empty, non-nil list", pr.SideEffects)
	}
	if !h.capitalUSD.Equal(dec("560.7476635514019")) {
		t.Errorf("assess() capital = %s; want the whole amount, it is new money", h.capitalUSD)
	}
}

// At 10 USD a unit it buys 56 units, 560 USD. That leaves the crash at
// (-180 + 560*0.027) / 2060 = -0.08004, a hair short, so the proposal is
// partial. Flooring must not be passed off as reaching the target.
func TestAssess_FlooringLeavesItShortAndIsPartial(t *testing.T) {
	t.Parallel()

	w := newWorld(t)
	price10 := dec("10")
	h, rej := w.assess(t, "GLD", source{kind: domain.SourceNewMoney}, dec("560.7476635514019"), &price10)
	if rej != accepted {
		t.Fatalf("assess() rejection = %v; want accepted", rej)
	}
	pr := h.proposal
	if !pr.Partial || h.reachesTau {
		t.Errorf("assess() partial %v, reaches tau %v; want true, false", pr.Partial, h.reachesTau)
	}
	if !pr.EstimatedQuantity.Equal(dec("56")) || !pr.AmountUSD.Equal(dec("560")) || !pr.ResidualAmount.Equal(dec("0.75")) || pr.QuantityRequiresQuote {
		t.Errorf("assess() = %s units, %s USD, residual %s, requires quote %v; want 56, 560, 0.75, false",
			pr.EstimatedQuantity, pr.AmountUSD, pr.ResidualAmount, pr.QuantityRequiresQuote)
	}
}

// Moving 100% of the dollar cash into GLD is not enough (it needs 2222), so
// the swap is partial: (-180 + 500*0.027) / 1500 = -0.111.
func TestAssess_SwapFromCashCappedByTheCash(t *testing.T) {
	t.Parallel()

	w := newWorld(t)
	h, rej := w.assess(t, "GLD", source{kind: domain.SourceCash, symbol: domain.SymbolCashUSD}, dec("500"), nil)
	if rej != accepted {
		t.Fatalf("assess() rejection = %v; want accepted", rej)
	}
	if !h.proposal.Partial || !h.fromCash || !h.capitalUSD.IsZero() {
		t.Errorf("assess() partial %v, from cash %v, capital %s; want true, true, 0", h.proposal.Partial, h.fromCash, h.capitalUSD)
	}
	if !near(h.improvement, -166.5/1500+0.12) {
		t.Errorf("assess() improvement = %v; want %v", h.improvement, -166.5/1500+0.12)
	}
}

// NVDA is worth 100 USD a unit. It needs 289.86 to reach tau, but whole units
// give 2 (200 USD). It sells 2 units and the proposal says how many.
func TestAssess_SwapFromPositionSellsWholeUnits(t *testing.T) {
	t.Parallel()

	w := newWorld(t)
	src := source{kind: domain.SourcePosition, symbol: "NVDA", unitPriceUSD: dec("100")}
	h, rej := w.assess(t, "GLD", src, dec("289.8550724637681"), nil)
	if rej != accepted {
		t.Fatalf("assess() rejection = %v; want accepted", rej)
	}
	pr := h.proposal
	if !pr.SellQuantity.Equal(dec("2")) || !pr.SellPriceUsed.Equal(dec("100")) || !pr.AmountUSD.Equal(dec("200")) {
		t.Errorf("assess() sells %s at %s for %s; want 2 at 100 for 200", pr.SellQuantity, pr.SellPriceUsed, pr.AmountUSD)
	}
	if !pr.Partial || h.fromCash || !h.capitalUSD.IsZero() {
		t.Errorf("assess() partial %v, from cash %v, capital %s; want true, false, 0", pr.Partial, h.fromCash, h.capitalUSD)
	}
}

// PESO does not move in the crash, so 750 of it would lift the crash to -0.08.
// But at +50% on the CCL it loses a third in dollars, and the second scenario
// falls to -0.111, below its floor of -0.085. The guard must turn it down.
func TestAssess_GuardRejectsAHedgeThatHurtsAnotherScenario(t *testing.T) {
	t.Parallel()

	w := newWorld(t)
	h, rej := w.assess(t, "PESO", source{kind: domain.SourceNewMoney}, dec("750"), nil)
	if rej != rejectedFloor {
		t.Errorf("assess(PESO) rejection = %v; want rejectedFloor", rej)
	}
	if h.proposal.Antidote != "" {
		t.Errorf("assess(PESO) returned a proposal %+v; want none", h.proposal)
	}
}
