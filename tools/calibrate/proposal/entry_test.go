package proposal

import (
	"errors"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/tizianno/chaos-iol/internal/domain"
	"github.com/tizianno/chaos-iol/tools/calibrate/estimate"
	"github.com/tizianno/chaos-iol/tools/calibrate/fit"
	"github.com/tizianno/chaos-iol/tools/calibrate/plan"
)

const epsilon = 1e-9

type betas = map[domain.RiskFactor]float64

func usdTarget() plan.Target {
	return plan.Target{
		Symbol: "NVDA", Method: plan.MethodRegression, Native: domain.USD, Ticker: "NVDA",
		Regressors: []domain.RiskFactor{domain.FactorUSBroad, domain.FactorUSTech},
	}
}

// window builds a fit result whose coefficients follow the regressor order.
func window(years int, r2, oos float64, coef ...float64) fit.WindowResult {
	return fit.WindowResult{
		Years: years,
		Result: fit.Result{
			Lambda: 0.1, OutOfSampleR2: oos, NTrain: 182, NTest: 78,
			Final: estimate.Fit{Beta: coef, R2: r2},
		},
	}
}

func assertBetas(t *testing.T, name string, got, want betas) {
	t.Helper()
	if len(got) != len(want) {
		t.Errorf("%s = %v; want %v", name, got, want)
		return
	}
	for f, w := range want {
		if g, ok := got[f]; !ok || math.Abs(g-w) > epsilon {
			t.Errorf("%s[%s] = %v; want %v", name, f, g, w)
		}
	}
}

func TestRegressionDollarAsset(t *testing.T) {
	t.Parallel()
	windows := []fit.WindowResult{
		window(5, 0.81234567, 0.5, 0.2549, 1.4549),
		{Years: 3, Err: fit.ErrTooFewWeeks},
		window(2, 0.7, 0.4, 0.3, 1.2),
	}
	e := Regression(usdTarget(), betas{domain.FactorUSTech: 1.45, domain.FactorUSBroad: 0.25}, windows)
	if e.Kept {
		t.Fatalf("entry kept with warnings %v", e.Warnings)
	}
	assertBetas(t, "Proposed", e.Proposed, betas{domain.FactorUSBroad: 0.25, domain.FactorUSTech: 1.45, domain.FactorFXCCL: 0})
	if len(e.Windows) != 3 {
		t.Fatalf("Windows = %d; want 3", len(e.Windows))
	}
	w := e.Windows[0]
	if w.Years != 5 || w.Weeks != 260 || math.Abs(w.R2InSample-0.8123) > epsilon || math.Abs(w.R2OutOfSample-0.5) > epsilon {
		t.Errorf("base window = %+v; want 5 years, 260 weeks, R2 0.8123 and 0.5", w)
	}
	assertBetas(t, "window 2 years", e.Windows[2].Betas, betas{domain.FactorUSBroad: 0.3, domain.FactorUSTech: 1.2, domain.FactorFXCCL: 0})
	if e.Windows[1].Error == "" || len(e.Windows[1].Betas) != 0 {
		t.Errorf("failed window = %+v; want an error and no betas", e.Windows[1])
	}
}

// The engine wants the pass-through of the peso price, which is 1 + gamma.
func TestRegressionPesoShare(t *testing.T) {
	t.Parallel()
	target := plan.Target{
		Symbol: "GGAL", Method: plan.MethodRegression, Native: domain.ARS,
		Regressors: []domain.RiskFactor{domain.FactorARSovereign, domain.FactorFXCCL, domain.FactorUSBroad},
	}
	e := Regression(target, betas{}, []fit.WindowResult{window(5, 0.5, 0.3, 0.4, -0.304, 0.5)})
	assertBetas(t, "Proposed", e.Proposed, betas{domain.FactorARSovereign: 0.4, domain.FactorFXCCL: 0.7, domain.FactorUSBroad: 0.5})
}

// JSON would print -0 for a negative zero, and a reviewer would read it as a
// negative beta.
func TestRegressionHasNoNegativeZero(t *testing.T) {
	t.Parallel()
	e := Regression(usdTarget(), betas{}, []fit.WindowResult{window(5, 0.5, 0.3, -0.001, 1)})
	if v := e.Proposed[domain.FactorUSBroad]; v != 0 || math.Signbit(v) {
		t.Errorf("Proposed[US_BROAD] = %v (signbit %v); want +0", v, math.Signbit(v))
	}
	if v := round(-0.004, 2); math.Signbit(v) {
		t.Errorf("round(-0.004, 2) = %v; want +0", v)
	}
}

func TestRegressionReportsClamp(t *testing.T) {
	t.Parallel()
	e := Regression(usdTarget(), betas{}, []fit.WindowResult{window(5, 0.5, 0.3, 0.2, 7)})
	assertBetas(t, "Proposed", e.Proposed, betas{domain.FactorUSBroad: 0.2, domain.FactorUSTech: 5, domain.FactorFXCCL: 0})
	if !slices.Equal(e.Clamped, []domain.RiskFactor{domain.FactorUSTech}) {
		t.Errorf("Clamped = %v; want [US_TECH]", e.Clamped)
	}
}

// A failed calibration must leave the catalog betas in place and say so, not
// fill in a number.
func TestRegressionKeepsCatalogWhenBaseFails(t *testing.T) {
	t.Parallel()
	current := betas{domain.FactorUSTech: 1.45}
	tests := []struct {
		name    string
		windows []fit.WindowResult
	}{
		{name: "base window failed", windows: []fit.WindowResult{{Years: 5, Err: errors.New("boom")}, window(3, 0.5, 0.3, 0.2, 1)}},
		{name: "no windows", windows: nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e := Regression(usdTarget(), current, tt.windows)
			if len(tt.windows) > 0 && !strings.Contains(e.Warnings[0], "base window failed") {
				t.Errorf("warning = %q; want it to say the base window failed", e.Warnings[0])
			}
			if !e.Kept || len(e.Proposed) != 0 || len(e.Warnings) != 1 {
				t.Errorf("entry = kept %v, proposed %v, warnings %v; want kept, empty, one warning", e.Kept, e.Proposed, e.Warnings)
			}
			if len(e.Changes()) != 0 {
				t.Errorf("a kept entry has changes %v", e.Changes())
			}
			assertBetas(t, "Current", e.Current, current)
		})
	}
}

func TestFixed(t *testing.T) {
	t.Parallel()
	qqq := plan.Target{Symbol: "QQQ", Method: plan.MethodIdentity, Native: domain.USD, Fixed: betas{domain.FactorUSTech: 1}}
	e := Fixed(qqq, betas{domain.FactorUSTech: 1.1, domain.FactorUSBroad: 0.2})
	assertBetas(t, "QQQ", e.Proposed, betas{domain.FactorUSTech: 1, domain.FactorFXCCL: 0})
	if qqq.Fixed[domain.FactorFXCCL] != 0 || len(qqq.Fixed) != 1 {
		t.Errorf("Fixed changed the target: %v", qqq.Fixed)
	}

	cash := plan.Target{Symbol: "CASH_ARS", Method: plan.MethodDefinition, Native: domain.ARS, Fixed: betas{}}
	e = Fixed(cash, betas{})
	if e.Kept || e.Proposed == nil || len(e.Proposed) != 0 {
		t.Errorf("cash entry = kept %v, proposed %v; want not kept and an empty map", e.Kept, e.Proposed)
	}
}

func TestAnalyticalChangesOnlyRates(t *testing.T) {
	t.Parallel()
	current := betas{domain.FactorFXCCL: 0, domain.FactorARSRates: 0.85}
	target := plan.Target{Symbol: "S29E7", Method: plan.MethodAnalytical, Native: domain.ARS, Note: "from duration"}
	e := Analytical(target, current, 0.083333, "1 month over 1 year")
	assertBetas(t, "Proposed", e.Proposed, betas{domain.FactorFXCCL: 0, domain.FactorARSRates: 0.08})
	if current[domain.FactorARSRates] != 0.85 {
		t.Errorf("Analytical changed the catalog betas: %v", current)
	}
	if e.Note != "from duration: 1 month over 1 year" {
		t.Errorf("Note = %q", e.Note)
	}
}

func TestAlias(t *testing.T) {
	t.Parallel()
	source := Fixed(plan.Target{Symbol: "GOOGL", Method: plan.MethodIdentity, Native: domain.USD, Fixed: betas{domain.FactorUSTech: 1}}, betas{})
	target := plan.Target{Symbol: "GOGL", Method: plan.MethodAlias, AliasOf: "GOOGL"}
	e := Alias(target, betas{domain.FactorUSTech: 1.1}, source)
	assertBetas(t, "Proposed", e.Proposed, source.Proposed)
	e.Proposed[domain.FactorUSTech] = 9
	if source.Proposed[domain.FactorUSTech] != 1 {
		t.Error("the alias shares its map with the source")
	}

	kept := Alias(target, betas{}, Kept(plan.Target{Symbol: "GOOGL"}, betas{}, "no data"))
	if !kept.Kept || len(kept.Warnings) != 1 {
		t.Errorf("alias of a kept source = kept %v, warnings %v; want kept with a warning", kept.Kept, kept.Warnings)
	}
}

func TestChanges(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name        string
		current     betas
		proposed    betas
		wantFlagged bool
	}{
		{name: "change of exactly the threshold is not flagged", current: betas{domain.FactorARSRates: 0.85}, proposed: betas{domain.FactorARSRates: 0.55}},
		{name: "change above the threshold is flagged", current: betas{domain.FactorARSRates: 0.85}, proposed: betas{domain.FactorARSRates: 0.54}, wantFlagged: true},
		{name: "increase above the threshold is flagged", current: betas{domain.FactorUSTech: 1}, proposed: betas{domain.FactorUSTech: 1.31}, wantFlagged: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e := Entry{Current: tt.current, Proposed: tt.proposed}
			got := e.Changes()
			if len(got) != 1 || got[0].Flagged != tt.wantFlagged {
				t.Errorf("Changes = %+v; want one change with Flagged %v", got, tt.wantFlagged)
			}
		})
	}

	e := Entry{
		Current:  betas{domain.FactorUSTech: 1, domain.FactorFXCCL: 0, domain.FactorARSRates: 0.2},
		Proposed: betas{domain.FactorUSTech: 1.2, domain.FactorFXCCL: 0, domain.FactorUSBroad: 0.1},
	}
	got := e.Changes()
	want := []Change{
		{Factor: domain.FactorARSRates, Current: 0.2, Proposed: 0, Delta: -0.2},
		{Factor: domain.FactorUSBroad, Current: 0, Proposed: 0.1, Delta: 0.1},
		{Factor: domain.FactorUSTech, Current: 1, Proposed: 1.2, Delta: 0.2},
	}
	if len(got) != len(want) {
		t.Fatalf("Changes = %+v; want %+v", got, want)
	}
	for i := range want {
		if got[i].Factor != want[i].Factor || math.Abs(got[i].Delta-want[i].Delta) > epsilon ||
			got[i].Current != want[i].Current || got[i].Proposed != want[i].Proposed {
			t.Errorf("Changes[%d] = %+v; want %+v", i, got[i], want[i])
		}
	}
}
