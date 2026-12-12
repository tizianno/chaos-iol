package engine

import (
	"slices"
	"testing"

	"github.com/tizianno/chaos-iol/internal/domain"
)

func only(f domain.RiskFactor) map[domain.RiskFactor]float64 {
	return map[domain.RiskFactor]float64{f: 1}
}

// Four different tickers that all depend on US tech look diversified by name
// and are not. This is the false-diversification alert.
func TestConcentration_FalseDiversification(t *testing.T) {
	t.Parallel()

	b := testBook(
		line("AAPL", domain.USD, "100", "125000", only(domain.FactorUSTech)),
		line("AMZN", domain.USD, "100", "125000", only(domain.FactorUSTech)),
		line("MSFT", domain.USD, "100", "125000", only(domain.FactorUSTech)),
		line("NVDA", domain.USD, "100", "125000", only(domain.FactorUSTech)),
	)
	got := b.concentration()
	if !got.FalseDiversification {
		t.Error("concentration() alert = false; want true for 4 tickers on one factor")
	}
	if !near(got.HHITicker, 0.25) || !near(got.HHIFactor, 1) || !near(got.FDI, 0.75) {
		t.Errorf("concentration() HHI_ticker %v HHI_factor %v FDI %v; want 0.25, 1, 0.75", got.HHITicker, got.HHIFactor, got.FDI)
	}
	if got.DominantFactor != domain.FactorUSTech {
		t.Errorf("concentration() dominant factor = %q; want US_TECH", got.DominantFactor)
	}
	if want := []string{"AAPL", "AMZN", "MSFT", "NVDA"}; !slices.Equal(got.CollapsingSymbols, want) {
		t.Errorf("concentration() collapsing symbols = %v; want %v", got.CollapsingSymbols, want)
	}
}

// The alert needs at least 4 tickers, even when everything is concentrated.
func TestConcentration_ThreeTickersNeverAlert(t *testing.T) {
	t.Parallel()

	b := testBook(
		line("AAPL", domain.USD, "100", "125000", only(domain.FactorUSTech)),
		line("MSFT", domain.USD, "100", "125000", only(domain.FactorUSTech)),
		line("NVDA", domain.USD, "100", "125000", only(domain.FactorUSTech)),
	)
	if got := b.concentration(); got.FalseDiversification {
		t.Errorf("concentration() alert = true with 3 tickers (HHI_factor %v); want false", got.HHIFactor)
	}
}

// Four tickers on four different factors: no alert and no false diversification.
func TestConcentration_DiversifiedBook(t *testing.T) {
	t.Parallel()

	b := testBook(
		line("BOND", domain.USD, "100", "125000", only(domain.FactorARSovereign)),
		line("GLD", domain.USD, "100", "125000", only(domain.FactorCommodities)),
		line("SPY", domain.USD, "100", "125000", only(domain.FactorUSBroad)),
		line("TECH", domain.USD, "100", "125000", only(domain.FactorUSTech)),
	)
	got := b.concentration()
	if got.FalseDiversification || !near(got.HHIFactor, 0.25) || !near(got.FDI, 0) {
		t.Errorf("concentration() = alert %v HHI_factor %v FDI %v; want false, 0.25, 0", got.FalseDiversification, got.HHIFactor, got.FDI)
	}
}

// Pesos carry an implicit FX exposure, so a book of only pesos depends on one
// factor. Cash is left out of the ticker index.
func TestConcentration_OnlyPesoCash(t *testing.T) {
	t.Parallel()

	b := testBook(line(domain.SymbolCashARS, domain.ARS, "100", "125000", nil))
	got := b.concentration()
	if got.DominantFactor != domain.FactorFXCCL || !near(got.HHIFactor, 1) {
		t.Errorf("concentration() dominant %q HHI_factor %v; want FX_CCL and 1", got.DominantFactor, got.HHIFactor)
	}
	if got.HHITicker != 0 || got.FDI != 0 || got.FalseDiversification {
		t.Errorf("concentration() HHI_ticker %v FDI %v alert %v; want 0, 0, false with no tickers", got.HHITicker, got.FDI, got.FalseDiversification)
	}
}

// All dollar cash has no factor exposure at all, so nothing divides by zero.
func TestConcentration_OnlyDollarCash(t *testing.T) {
	t.Parallel()

	b := testBook(line(domain.SymbolCashUSD, domain.USD, "100", "125000", nil))
	got := b.concentration()
	if got.DominantFactor != "" || got.HHIFactor != 0 || got.FDI != 0 {
		t.Errorf("concentration() = dominant %q HHI_factor %v FDI %v; want none, 0, 0", got.DominantFactor, got.HHIFactor, got.FDI)
	}
}

func TestDominantLossFactor(t *testing.T) {
	t.Parallel()

	nvda := map[domain.RiskFactor]float64{domain.FactorUSTech: 1.45, domain.FactorUSBroad: 0.25}
	b := testBook(
		line(domain.SymbolCashARS, domain.ARS, "100", "125000", nil),
		line("NVDA", domain.USD, "1000", "1250000", nvda),
	)
	tests := []struct {
		name   string
		shocks map[domain.RiskFactor]float64
		want   domain.RiskFactor
		wantOK bool
	}{
		// Losses: US_TECH 1450 * -0.18 = -261, US_BROAD 250 * -0.09 = -22.5.
		{"tech crash", map[domain.RiskFactor]float64{domain.FactorUSTech: -0.18, domain.FactorUSBroad: -0.09}, domain.FactorUSTech, true},
		// Pesos carry an implicit -1 exposure to FX: 100 * -1 * 0.25 = -25.
		{"peso devaluation hurts through FX", map[domain.RiskFactor]float64{domain.FactorFXCCL: 0.25}, domain.FactorFXCCL, true},
		// The same FX exposure gains when the peso appreciates, so nothing loses.
		{"peso appreciation costs nothing", map[domain.RiskFactor]float64{domain.FactorFXCCL: -0.12}, "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, ok := b.dominantLossFactor(scenario(tt.shocks))
			if got != tt.want || ok != tt.wantOK {
				t.Errorf("dominantLossFactor(%s) = %q, %v; want %q, %v", tt.name, got, ok, tt.want, tt.wantOK)
			}
		})
	}
}

// Equal losses must always give the same answer: the first factor by name.
func TestDominantLossFactor_TieGoesToFirstName(t *testing.T) {
	t.Parallel()

	b := testBook(
		line("A", domain.USD, "100", "125000", only(domain.FactorUSTech)),
		line("B", domain.USD, "100", "125000", only(domain.FactorUSBroad)),
	)
	s := scenario(map[domain.RiskFactor]float64{domain.FactorUSTech: -0.1, domain.FactorUSBroad: -0.1})
	if got, _ := b.dominantLossFactor(s); got != domain.FactorUSBroad {
		t.Errorf("dominantLossFactor(tie) = %q; want US_BROAD, the first name", got)
	}
}
