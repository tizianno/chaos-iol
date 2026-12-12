package engine

import (
	"math"
	"testing"

	"github.com/tizianno/chaos-iol/internal/domain"
)

const epsilon = 1e-9

func near(got, want float64) bool { return math.Abs(got-want) <= epsilon }

func profile(native domain.Currency, betas map[domain.RiskFactor]float64) domain.AssetProfile {
	return domain.AssetProfile{Symbol: "X", NativeCurrency: native, Sensitivities: betas}
}

func scenario(shocks map[domain.RiskFactor]float64) domain.Scenario {
	return domain.Scenario{ID: "s", Shocks: shocks}
}

// With the CCL up 25%, a peso asset with no FX beta loses 20% in dollars and a
// dollar asset does not move.
func TestReturnIn_FXJump(t *testing.T) {
	t.Parallel()

	fxJump := scenario(map[domain.RiskFactor]float64{domain.FactorFXCCL: 0.25})
	tests := []struct {
		name         string
		p            domain.AssetProfile
		wantUSD      float64
		wantARS      float64
		wantFlagging bool
	}{
		{"cash ARS", profile(domain.ARS, nil), -0.20, 0, false},
		{"LECAP with no FX beta", profile(domain.ARS, map[domain.RiskFactor]float64{domain.FactorARSRates: 0.85}), -0.20, 0, false},
		{"cash USD", profile(domain.USD, nil), 0, 0.25, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := returnIn(tt.p, fxJump)
			if err != nil {
				t.Fatalf("returnIn(%s) error = %v; want nil", tt.name, err)
			}
			if !near(got.usd, tt.wantUSD) || !near(got.ars, tt.wantARS) || got.clamped != tt.wantFlagging {
				t.Errorf("returnIn(%s) = USD %v ARS %v clamped %v; want USD %v ARS %v clamped %v",
					tt.name, got.usd, got.ars, got.clamped, tt.wantUSD, tt.wantARS, tt.wantFlagging)
			}
		})
	}
}

// A local bank passes part of the FX move through: -14% from sovereign risk
// plus 0.5 * 25% from FX is -1.5% in pesos, which is about -21.2% in dollars.
func TestReturnIn_ARSNativeFXPassThrough(t *testing.T) {
	t.Parallel()

	bank := profile(domain.ARS, map[domain.RiskFactor]float64{domain.FactorARSovereign: 1.4, domain.FactorFXCCL: 0.5})
	s := scenario(map[domain.RiskFactor]float64{
		domain.FactorFXCCL: 0.25, domain.FactorARSovereign: -0.10, domain.FactorARSRates: -0.04,
	})
	got, err := returnIn(bank, s)
	if err != nil {
		t.Fatalf("returnIn(bank) error = %v; want nil", err)
	}
	wantARS := -0.015
	wantUSD := 0.985/1.25 - 1
	if !near(got.ars, wantARS) || !near(got.usd, wantUSD) {
		t.Errorf("returnIn(bank) = USD %v ARS %v; want USD %v ARS %v", got.usd, got.ars, wantUSD, wantARS)
	}
}

// The native return is -0.95 and the FX term would push the peso return to
// -1.046. Without the second clamp the dollar return would be below -100%.
func TestReturnIn_SecondClampKeepsDollarReturnFinite(t *testing.T) {
	t.Parallel()

	asset := profile(domain.ARS, map[domain.RiskFactor]float64{domain.FactorARSovereign: 1, domain.FactorFXCCL: 0.8})
	s := scenario(map[domain.RiskFactor]float64{domain.FactorARSovereign: -0.95, domain.FactorFXCCL: -0.12})
	got, err := returnIn(asset, s)
	if err != nil {
		t.Fatalf("returnIn() error = %v; want nil", err)
	}
	wantUSD := 0.05/0.88 - 1
	if !near(got.ars, -0.95) || !near(got.usd, wantUSD) || !got.clamped {
		t.Errorf("returnIn() = USD %v ARS %v clamped %v; want USD %v ARS -0.95 clamped true", got.usd, got.ars, got.clamped, wantUSD)
	}
}

func TestReturnIn_UpperClamp(t *testing.T) {
	t.Parallel()

	asset := profile(domain.USD, map[domain.RiskFactor]float64{domain.FactorUSTech: 5})
	s := scenario(map[domain.RiskFactor]float64{domain.FactorUSTech: 0.8}) // 5 * 0.8 = 4
	got, err := returnIn(asset, s)
	if err != nil {
		t.Fatalf("returnIn() error = %v; want nil", err)
	}
	if !near(got.usd, ClampMax) || !got.clamped {
		t.Errorf("returnIn() USD = %v clamped %v; want %v clamped true", got.usd, got.clamped, ClampMax)
	}
}

// An asset with no native currency has no defined translation. It must fail
// instead of being valued as if it were in pesos.
func TestReturnIn_RejectsUnknownNativeCurrency(t *testing.T) {
	t.Parallel()

	if _, err := returnIn(profile("", nil), scenario(nil)); err == nil {
		t.Error("returnIn() with no native currency error = nil; want an error")
	}
}
