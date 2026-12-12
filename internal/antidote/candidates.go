package antidote

import (
	"math"

	"github.com/tizianno/chaos-iol/internal/domain"
	"github.com/tizianno/chaos-iol/internal/engine"
)

// candidate is a curated antidote that passed the filters for one scenario.
type candidate struct {
	def     domain.AntidoteDef
	profile domain.AssetProfile
}

// eligibleCandidates keeps the antidotes worth sizing for the worst scenario s.
// It drops an antidote when:
//
//   - its profile is a guess (a fallback or an UNKNOWN class), because an
//     unknown asset must never be proposed as a hedge;
//   - it is less liquid than its own minimum;
//   - it also loses through the dominant loss factor d* in s, by more than
//     DominantBetaMax. The test is directional on purpose: in a peso
//     appreciation a peso instrument has a negative exposure to FX_CCL and
//     gains, so it stays. In a devaluation the same instrument loses, so it goes.
//
// With no dominant factor nothing is dropped for the last reason. The result
// keeps the order of the universe.
func eligibleCandidates(universe []domain.AntidoteDef, resolver engine.ProfileResolver, s domain.Scenario, dominant domain.RiskFactor, hasDominant bool) []candidate {
	out := make([]candidate, 0, len(universe))
	for _, def := range universe {
		profile := resolver.Resolve(def.Symbol)
		if profile.Resolution == domain.ResolvedFallback || profile.Class == domain.ClassUnknown {
			continue
		}
		if profile.LiquidityScore < def.MinLiquidityScore {
			continue
		}
		if hasDominant {
			beta := engine.BetaEff(profile, dominant)
			if beta*s.Shocks[dominant] < 0 && math.Abs(beta) > DominantBetaMax {
				continue
			}
		}
		out = append(out, candidate{def: def, profile: profile})
	}
	return out
}
