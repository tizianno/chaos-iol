package proposal

import (
	"testing"

	"github.com/tizianno/chaos-iol/internal/domain"
	"github.com/tizianno/chaos-iol/tools/calibrate/plan"
)

// fakeResolver gives a catalog hit for known symbols, a heuristic dollar species
// for a symbol ending in D whose base is known, and a fallback for the rest.
type fakeResolver map[string]betas

func (f fakeResolver) Resolve(symbol string) domain.AssetProfile {
	if b, ok := f[symbol]; ok {
		return domain.AssetProfile{Symbol: symbol, Sensitivities: copyBetas(b), Resolution: domain.ResolvedCatalog}
	}
	if n := len(symbol); n > 1 && symbol[n-1] == 'D' {
		if b, ok := f[symbol[:n-1]]; ok {
			s := copyBetas(b)
			s[domain.FactorFXCCL] = 0
			return domain.AssetProfile{Symbol: symbol, Sensitivities: s, Resolution: domain.ResolvedHeuristic}
		}
	}
	return domain.AssetProfile{Symbol: symbol, Sensitivities: betas{}, Resolution: domain.ResolvedFallback}
}

func copyBetas(in betas) betas {
	out := make(betas, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func TestOverlayResolve(t *testing.T) {
	t.Parallel()
	base := fakeResolver{
		"GGAL": {domain.FactorFXCCL: 1, domain.FactorARSovereign: 0.9},
		"KO":   {domain.FactorUSBroad: 0.5},
		"AE38": {domain.FactorARSovereign: 1.4},
	}
	entries := []Entry{
		{Symbol: "GGAL", Proposed: betas{domain.FactorFXCCL: 0.7, domain.FactorARSovereign: 0.4}},
		{Symbol: "AE38", Kept: true, Proposed: betas{}},
	}
	o := NewOverlay(base, entries)

	assertBetas(t, "GGAL", o.Resolve("GGAL").Sensitivities, betas{domain.FactorFXCCL: 0.7, domain.FactorARSovereign: 0.4})
	assertBetas(t, "KO untouched", o.Resolve("KO").Sensitivities, betas{domain.FactorUSBroad: 0.5})
	assertBetas(t, "AE38 kept", o.Resolve("AE38").Sensitivities, betas{domain.FactorARSovereign: 1.4})
	// The dollar species follows the calibrated base, with no FX exposure.
	assertBetas(t, "GGALD", o.Resolve("GGALD").Sensitivities, betas{domain.FactorFXCCL: 0, domain.FactorARSovereign: 0.4})
	// A species of an asset that was not calibrated keeps the catalog derivation.
	assertBetas(t, "KOD", o.Resolve("KOD").Sensitivities, betas{domain.FactorFXCCL: 0, domain.FactorUSBroad: 0.5})
	if p := o.Resolve("UNKNOWN"); p.Resolution != domain.ResolvedFallback || len(p.Sensitivities) != 0 {
		t.Errorf("unknown symbol = %+v; want an untouched fallback", p)
	}
}

// Bug it catches: a resolver that hands out its own map, so one run changes the
// proposal that the next run reads.
func TestOverlayDoesNotShareMaps(t *testing.T) {
	t.Parallel()
	e := Entry{Symbol: "GGAL", Proposed: betas{domain.FactorFXCCL: 0.7}}
	o := NewOverlay(fakeResolver{"GGAL": {}}, []Entry{e})
	o.Resolve("GGAL").Sensitivities[domain.FactorFXCCL] = 9
	o.Resolve("GGALD").Sensitivities[domain.FactorUSTech] = 9
	assertBetas(t, "entry", e.Proposed, betas{domain.FactorFXCCL: 0.7})
	assertBetas(t, "second resolve", o.Resolve("GGAL").Sensitivities, betas{domain.FactorFXCCL: 0.7})

	// The overlay must also hold its own copy of the entry.
	e.Proposed[domain.FactorFXCCL] = 5
	assertBetas(t, "after the entry changes", o.Resolve("GGAL").Sensitivities, betas{domain.FactorFXCCL: 0.7})
}

func TestOverlayFromRealEntries(t *testing.T) {
	t.Parallel()
	target := plan.Target{Symbol: "QQQ", Method: plan.MethodIdentity, Native: domain.USD, Fixed: betas{domain.FactorUSTech: 1}}
	entries := []Entry{Fixed(target, betas{domain.FactorUSTech: 1.1})}
	o := NewOverlay(fakeResolver{"QQQ": {domain.FactorUSTech: 1.1}}, entries)
	assertBetas(t, "QQQ", o.Resolve("QQQ").Sensitivities, betas{domain.FactorUSTech: 1, domain.FactorFXCCL: 0})
}
