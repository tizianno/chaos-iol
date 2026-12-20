package catalog

import (
	"math"
	"testing"

	"github.com/tizianno/chaos-iol/internal/domain"
)

// Bug it catches: a ticker that panics the resolver, or a profile the engine
// cannot trust: an unknown resolution level, a non-finite beta, or an
// FX pass-through on a dollar asset (which would count the FX shock twice).
func FuzzResolve(f *testing.F) {
	c, err := Load()
	if err != nil {
		f.Fatalf("Load() error = %v; want nil", err)
	}
	for _, s := range []string{"NVDA", "AL30D", "GOGLD", "S29E7", "S31M", "AL30X", "FCIXYZ", "D", "C", "", "ſ", "<b>", "A\x00", "PRCPPEB-24H", "gld.ba"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, symbol string) {
		p := c.Resolve(symbol)
		switch p.Resolution {
		case domain.ResolvedCatalog, domain.ResolvedHeuristic, domain.ResolvedFallback:
		default:
			t.Errorf("Resolve(%q) resolution = %q; want catalog, heuristic, or fallback", symbol, p.Resolution)
		}
		if p.NativeCurrency != domain.ARS && p.NativeCurrency != domain.USD {
			t.Errorf("Resolve(%q) native currency = %q; want ARS or USD", symbol, p.NativeCurrency)
		}
		for factor, beta := range p.Sensitivities {
			if math.IsNaN(beta) || math.IsInf(beta, 0) || beta < -5 || beta > 5 {
				t.Errorf("Resolve(%q) beta for %s = %v; want a finite value in [-5, 5]", symbol, factor, beta)
			}
		}
		if p.NativeCurrency == domain.USD && p.Sensitivities[domain.FactorFXCCL] != 0 {
			t.Errorf("Resolve(%q) is USD-native with FX_CCL beta %v; want 0", symbol, p.Sensitivities[domain.FactorFXCCL])
		}
		if p.Resolution == domain.ResolvedFallback && p.Class != domain.ClassUnknown {
			t.Errorf("Resolve(%q) fallback class = %q; want UNKNOWN", symbol, p.Class)
		}
	})
}
