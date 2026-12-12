package engine

import (
	"github.com/tizianno/chaos-iol/internal/domain"
)

// isCash reports whether a holding is one of the two synthetic cash lines.
func isCash(h holding) bool {
	return h.symbol == domain.SymbolCashARS || h.symbol == domain.SymbolCashUSD
}

// BetaEff is the structural exposure of an asset to a factor.
//
// An ARS-native asset has an implicit short position in FX_CCL: -(1 - beta_FX).
// A USD-native asset has none.
func BetaEff(p domain.AssetProfile, f domain.RiskFactor) float64 {
	beta := p.Sensitivities[f]
	if f != domain.FactorFXCCL {
		return beta
	}
	if p.NativeCurrency == domain.ARS {
		return -(1 - beta)
	}
	return 0
}

// concentration measures how concentrated the book is, by ticker and by factor.
//
// Ticker concentration uses non-cash holdings only (N of them):
//
//	w_i = V_i_USD / sum of V_j_USD       HHI_ticker = sum of w_i^2
//
// Factor concentration is structural and includes cash, on a USD basis:
//
//	E_i_f = V_i_USD * betaEff_i_f
//	share_f = sum_i |E_i_f| / sum over all f' of sum_i |E_i_f'|
//	HHI_factor = sum_f share_f^2           FDI = max(0, HHI_factor - HHI_ticker)
//
// The alert fires only when N >= 4, HHI_ticker < 0.30, HHI_factor > 0.55, and
// at least two tickers depend on the dominant factor. The last rule is ours:
// the factor concentration includes cash, so peso cash alone can make FX_CCL
// dominant with no ticker behind it.
func (b book) concentration() domain.SPOF {
	spof := domain.SPOF{CollapsingSymbols: make([]string, 0)}

	var nonCash []int
	var nonCashTotal float64
	for i, h := range b.holdings {
		if !isCash(h) {
			nonCash = append(nonCash, i)
			nonCashTotal += domain.ToFloat(h.valueUSD)
		}
	}
	for _, i := range nonCash {
		w := domain.ToFloat(b.holdings[i].valueUSD) / nonCashTotal
		spof.HHITicker += w * w
	}

	// exposure[i][k] is |E| of holding i for factor domain.AllFactors[k].
	exposure := make([][]float64, len(b.holdings))
	factorTotal := make([]float64, len(domain.AllFactors))
	var total float64
	for i, h := range b.holdings {
		exposure[i] = make([]float64, len(domain.AllFactors))
		value := domain.ToFloat(h.valueUSD)
		for k, f := range domain.AllFactors {
			e := value * BetaEff(h.profile, f)
			if e < 0 {
				e = -e
			}
			exposure[i][k] = e
			factorTotal[k] += e
			total += e
		}
	}

	if total > 0 {
		// AllFactors is in name order, so a strict > keeps the first name on a tie.
		var best float64
		dominant := -1
		for k := range domain.AllFactors {
			share := factorTotal[k] / total
			spof.HHIFactor += share * share
			if share > best {
				best, dominant = share, k
			}
		}
		if dominant >= 0 {
			spof.DominantFactor = domain.AllFactors[dominant]
			for _, i := range nonCash {
				if largestFactor(exposure[i]) == dominant {
					spof.CollapsingSymbols = append(spof.CollapsingSymbols, b.holdings[i].symbol)
				}
			}
		}
	}

	if len(nonCash) > 0 {
		spof.FDI = max(0, spof.HHIFactor-spof.HHITicker)
	}
	spof.FalseDiversification = len(nonCash) >= FalseDivMinAssets &&
		spof.HHITicker < FalseDivTickerMax &&
		spof.HHIFactor > FalseDivFactorMin &&
		len(spof.CollapsingSymbols) >= FalseDivMinCollapsing
	return spof
}

// largestFactor returns the index of the largest exposure, or -1 if all are
// zero. On a tie the first index wins, which is the first factor by name.
func largestFactor(exposure []float64) int {
	var best float64
	idx := -1
	for k, e := range exposure {
		if e > best {
			best, idx = e, k
		}
	}
	return idx
}

// dominantLossFactor returns the factor that costs the book the most in a
// scenario, or false when no factor costs anything. The optimizer uses it only
// to rule out hedges that lose through the same factor; it is never shown.
//
//	L_f = sum over holdings of E_i_f * delta_f      (E is signed, in USD)
//	d*  = the factor with the most negative L_f     (a tie goes to the first name)
func (b book) dominantLossFactor(s domain.Scenario) (domain.RiskFactor, bool) {
	var worst float64
	found := domain.RiskFactor("")
	for _, f := range domain.AllFactors { // name order, so a strict < keeps the first name on a tie
		var loss float64
		for _, h := range b.holdings {
			loss += domain.ToFloat(h.valueUSD) * BetaEff(h.profile, f) * s.Shocks[f]
		}
		if loss < worst {
			worst, found = loss, f
		}
	}
	return found, found != ""
}
