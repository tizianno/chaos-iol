package proposal

import (
	"maps"
	"strings"

	"github.com/tizianno/chaos-iol/internal/domain"
	"github.com/tizianno/chaos-iol/internal/engine"
)

// Overlay is an engine.ProfileResolver that gives the proposed betas to the
// assets that have them and delegates everything else to the base resolver. It
// lets the engine and the optimizer run on the proposal without touching the
// catalog.
type Overlay struct {
	base  engine.ProfileResolver
	betas map[string]map[domain.RiskFactor]float64
}

// NewOverlay takes the proposed betas of every entry that is not kept.
func NewOverlay(base engine.ProfileResolver, entries []Entry) Overlay {
	betas := make(map[string]map[domain.RiskFactor]float64, len(entries))
	for _, e := range entries {
		if e.Kept {
			continue
		}
		betas[e.Symbol] = maps.Clone(e.Proposed)
	}
	return Overlay{base: base, betas: betas}
}

// Resolve returns the base profile with the proposed betas. A dollar species of
// a calibrated asset (a trailing D or C) gets the proposed betas of its base
// with FX_CCL at 0, the same way the catalog derives it.
func (o Overlay) Resolve(symbol string) domain.AssetProfile {
	p := o.base.Resolve(symbol)
	switch p.Resolution {
	case domain.ResolvedCatalog:
		if b, ok := o.betas[p.Symbol]; ok {
			p.Sensitivities = maps.Clone(b)
		}
	case domain.ResolvedHeuristic:
		if b, ok := o.speciesBetas(p.Symbol); ok {
			p.Sensitivities = b
		}
	}
	return p
}

func (o Overlay) speciesBetas(symbol string) (map[domain.RiskFactor]float64, bool) {
	if len(symbol) < 2 || !(strings.HasSuffix(symbol, "D") || strings.HasSuffix(symbol, "C")) {
		return nil, false
	}
	b, ok := o.betas[symbol[:len(symbol)-1]]
	if !ok {
		return nil, false
	}
	out := maps.Clone(b)
	out[domain.FactorFXCCL] = 0
	return out, true
}
