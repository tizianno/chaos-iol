package engine

import (
	"fmt"

	"github.com/tizianno/chaos-iol/internal/domain"
)

// assetReturn is the return of one asset in one scenario, as a fraction, seen
// from a USD holder and from an ARS holder. clamped is true when a clamp
// changed a value.
type assetReturn struct {
	usd     float64
	ars     float64
	clamped bool
}

// clamp limits a return to [ClampMin, ClampMax] and reports whether it moved.
func clamp(r float64) (float64, bool) {
	switch {
	case r < ClampMin:
		return ClampMin, true
	case r > ClampMax:
		return ClampMax, true
	default:
		return r, false
	}
}

// returnIn computes the return of an asset in a scenario.
//
// The native return leaves out the FX factor. The translation to the other
// currency is applied once, separately, so the FX shock is never added to an
// asset return twice.
//
// Native return: r_native = clamp(sum over f != FX_CCL of beta_f * delta_f).
//
//	USD-native: r_USD = r_native
//	            r_ARS = (1 + r_USD) * (1 + dFX) - 1
//	ARS-native: r_ARS = clamp(r_native + beta_FX * dFX)
//	            r_USD = (1 + r_ARS) / (1 + dFX) - 1
//
// The second clamp keeps 1 + r_ARS above zero, so r_USD stays above -1 even
// with r_native = -0.95, a positive FX beta, and a falling CCL. Shocks are
// validated to be above -1, so 1 + dFX is positive.
func returnIn(p domain.AssetProfile, s domain.Scenario) (assetReturn, error) {
	var sum float64
	for _, f := range domain.AllFactors { // fixed order, so the float sum is stable
		if f == domain.FactorFXCCL {
			continue
		}
		sum += p.Sensitivities[f] * s.Shocks[f]
	}
	native, clamped := clamp(sum)
	dFX := s.Shocks[domain.FactorFXCCL]

	switch p.NativeCurrency {
	case domain.USD:
		return assetReturn{usd: native, ars: (1+native)*(1+dFX) - 1, clamped: clamped}, nil
	case domain.ARS:
		ars, clampedFX := clamp(native + p.Sensitivities[domain.FactorFXCCL]*dFX)
		return assetReturn{usd: (1+ars)/(1+dFX) - 1, ars: ars, clamped: clamped || clampedFX}, nil
	default:
		return assetReturn{}, fmt.Errorf("asset %s has native currency %q; want ARS or USD", p.Symbol, p.NativeCurrency)
	}
}
