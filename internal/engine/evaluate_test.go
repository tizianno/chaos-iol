package engine

import (
	"testing"

	"github.com/tizianno/chaos-iol/internal/domain"
)

// Baseline, by hand (CCL 1250): the pesos lose 20 USD in fx_jump_25 and GLD
// gains 22.50 in us_tech_crash. The worst scenario is fx_jump_25.
func TestEvaluate_Baseline(t *testing.T) {
	t.Parallel()

	ev, err := newTestEngine(1).Evaluate(testPortfolio(), nil)
	if err != nil {
		t.Fatalf("Evaluate() error = %v; want nil", err)
	}
	if !ev.TotalUSD.Equal(dec("1150")) {
		t.Errorf("Evaluate() total = %s; want 1150", ev.TotalUSD)
	}
	if len(ev.Lines) != 3 || ev.Lines[0].Symbol != "CASH_ARS" || ev.Lines[2].Symbol != "GLD" {
		t.Fatalf("Evaluate() lines = %+v; want CASH_ARS, CASH_USD, GLD", ev.Lines)
	}
	worst := ev.Scenarios[ev.Worst()]
	if worst.ID != "fx_jump_25" || !near(worst.DrawdownUSD, -20.0/1150) {
		t.Errorf("Evaluate() worst = %s %v; want fx_jump_25 %v", worst.ID, worst.DrawdownUSD, -20.0/1150)
	}
	// Per line, in the order of Lines: only the pesos lose.
	if got := domain.ToFloat(worst.LineChangeUSD[0]); !near(got, -20) {
		t.Errorf("Evaluate() CASH_ARS change in fx_jump_25 = %v; want -20", got)
	}
	if worst.DominantLoss != domain.FactorFXCCL {
		t.Errorf("Evaluate() dominant loss in fx_jump_25 = %q; want FX_CCL", worst.DominantLoss)
	}
	// GLD loses a little through US_BROAD (1000 * 0.05 * -0.09) while it
	// gains through commodities, so US_BROAD is the factor that costs.
	if got := ev.Scenarios[0]; got.ID != "us_tech_crash" || got.DominantLoss != domain.FactorUSBroad {
		t.Errorf("Evaluate() us_tech_crash = %s dominant %q; want US_BROAD", got.ID, got.DominantLoss)
	}
}

// Moving the 100 USD of pesos into GLD removes the FX loss and adds
// 100 * 0.0225 = 2.25 to the tech crash: 24.75 / 1150 in total.
func TestEvaluate_WithTrades(t *testing.T) {
	t.Parallel()

	trades := []Trade{{"CASH_ARS", dec("-100")}, {"GLD", dec("100")}}
	ev, err := newTestEngine(1).Evaluate(testPortfolio(), trades)
	if err != nil {
		t.Fatalf("Evaluate() error = %v; want nil", err)
	}
	if !ev.TotalUSD.Equal(dec("1150")) {
		t.Errorf("Evaluate() total = %s; want 1150, the money only moved", ev.TotalUSD)
	}
	for _, s := range ev.Scenarios {
		want := 0.0
		if s.ID == "us_tech_crash" {
			want = 24.75 / 1150
		}
		if !near(s.DrawdownUSD, want) {
			t.Errorf("Evaluate() %s drawdown = %v; want %v", s.ID, s.DrawdownUSD, want)
		}
	}
	if _, err := newTestEngine(1).Evaluate(testPortfolio(), []Trade{{"CASH_USD", dec("-51")}}); err == nil {
		t.Error("Evaluate() selling more than held error = nil; want an error")
	}
}

func TestReturnUSD(t *testing.T) {
	t.Parallel()

	e := newTestEngine(1)
	scenarios := e.Scenarios()
	crash, fx := scenarios[0], scenarios[1]
	if got, err := e.ReturnUSD("GLD", crash); err != nil || !near(got, 0.0225) {
		t.Errorf("ReturnUSD(GLD, us_tech_crash) = %v, %v; want 0.0225", got, err)
	}
	if got, err := e.ReturnUSD(domain.SymbolCashARS, fx); err != nil || !near(got, -0.2) {
		t.Errorf("ReturnUSD(CASH_ARS, fx_jump_25) = %v, %v; want -0.2", got, err)
	}
}
