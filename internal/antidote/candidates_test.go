package antidote

import (
	"slices"
	"testing"

	"github.com/tizianno/chaos-iol/internal/domain"
)

// mapResolver returns the profile it holds, or a fallback profile.
type mapResolver map[string]domain.AssetProfile

func (r mapResolver) Resolve(symbol string) domain.AssetProfile {
	if p, ok := r[symbol]; ok {
		p.Symbol = symbol
		if p.Resolution == "" {
			p.Resolution = domain.ResolvedCatalog
		}
		return p
	}
	return domain.AssetProfile{Symbol: symbol, Class: domain.ClassUnknown, NativeCurrency: domain.USD, Resolution: domain.ResolvedFallback}
}

func usdAsset(liquidity float64, betas map[domain.RiskFactor]float64) domain.AssetProfile {
	return domain.AssetProfile{Class: domain.ClassCEDEAR, NativeCurrency: domain.USD, LiquidityScore: liquidity, Sensitivities: betas}
}

func universe(symbols ...string) []domain.AntidoteDef {
	out := make([]domain.AntidoteDef, 0, len(symbols))
	for _, s := range symbols {
		out = append(out, domain.AntidoteDef{Symbol: s, MinLiquidityScore: 0.70})
	}
	return out
}

func symbolsOf(cs []candidate) []string {
	out := make([]string, 0, len(cs))
	for _, c := range cs {
		out = append(out, c.def.Symbol)
	}
	return out
}

// In a tech crash d* is US_TECH (-0.18). An asset that loses through it by
// more than 0.30 is out. A small exposure stays, and so does an asset with
// none, and the file order is kept.
func TestEligibleCandidates_DropsWhatLosesThroughTheDominantFactor(t *testing.T) {
	t.Parallel()

	r := mapResolver{
		"GLD":   usdAsset(0.95, map[domain.RiskFactor]float64{domain.FactorCommodities: 0.9}),
		"TECH":  usdAsset(0.95, map[domain.RiskFactor]float64{domain.FactorUSTech: 1.0}),
		"KO":    usdAsset(0.94, map[domain.RiskFactor]float64{domain.FactorUSTech: 0.05}),
		"EDGE":  usdAsset(0.94, map[domain.RiskFactor]float64{domain.FactorUSTech: 0.30}),
		"ILLIQ": usdAsset(0.50, nil),
	}
	crash := domain.Scenario{ID: "us_tech_crash", Shocks: map[domain.RiskFactor]float64{domain.FactorUSTech: -0.18}}
	got := symbolsOf(eligibleCandidates(universe("GLD", "TECH", "KO", "EDGE", "ILLIQ", "NOPE"), r, crash, domain.FactorUSTech, true))
	want := []string{"GLD", "KO", "EDGE"}
	if !slices.Equal(got, want) {
		t.Errorf("eligibleCandidates() = %v; want %v (TECH loses through d*, ILLIQ is illiquid, NOPE is unknown)", got, want)
	}
}

// A peso instrument has an implicit -1 exposure to FX_CCL. It gains when the
// peso appreciates and loses when it devalues, so the same instrument is a
// valid hedge in one scenario and not in the other.
func TestEligibleCandidates_IsDirectional(t *testing.T) {
	t.Parallel()

	lecap := domain.AssetProfile{Class: domain.ClassLecapARS, NativeCurrency: domain.ARS, LiquidityScore: 0.9,
		Sensitivities: map[domain.RiskFactor]float64{domain.FactorARSRates: 0.85}}
	r := mapResolver{"S29E7": lecap}
	u := universe("S29E7")

	appreciation := domain.Scenario{ID: "carry_trap", Shocks: map[domain.RiskFactor]float64{domain.FactorFXCCL: -0.12}}
	if got := eligibleCandidates(u, r, appreciation, domain.FactorFXCCL, true); len(got) != 1 {
		t.Errorf("eligibleCandidates(peso appreciation) = %v; want the LECAP to stay", symbolsOf(got))
	}
	devaluation := domain.Scenario{ID: "fx_jump_25", Shocks: map[domain.RiskFactor]float64{domain.FactorFXCCL: 0.25}}
	if got := eligibleCandidates(u, r, devaluation, domain.FactorFXCCL, true); len(got) != 0 {
		t.Errorf("eligibleCandidates(devaluation) = %v; want the LECAP dropped", symbolsOf(got))
	}
}

func TestEligibleCandidates_NoDominantFactorDropsNothingForIt(t *testing.T) {
	t.Parallel()

	r := mapResolver{"TECH": usdAsset(0.95, map[domain.RiskFactor]float64{domain.FactorUSTech: 1.0})}
	crash := domain.Scenario{ID: "us_tech_crash", Shocks: map[domain.RiskFactor]float64{domain.FactorUSTech: -0.18}}
	if got := eligibleCandidates(universe("TECH"), r, crash, "", false); len(got) != 1 {
		t.Errorf("eligibleCandidates(no d*) = %v; want TECH kept", symbolsOf(got))
	}
}
