package antidote

import (
	"testing"

	"github.com/shopspring/decimal"

	"github.com/tizianno/chaos-iol/internal/domain"
)

func cand(symbol string) candidate {
	return candidate{def: domain.AntidoteDef{Symbol: symbol, MinLiquidityScore: 0.7}}
}

func (w world) hedgesFor(t *testing.T, req domain.AntidoteRequest, symbol string) ([]hedge, tally) {
	t.Helper()
	req.BaseCurrency = domain.USD
	if req.TargetMaxDrawdown == 0 {
		req.TargetMaxDrawdown = -0.08
	}
	scenario := w.opt.engine.Scenarios()[w.worst]
	hs, tl, err := w.opt.hedgesFor(w.p, req, w.before, w.worst, scenario, cand(symbol))
	if err != nil {
		t.Fatalf("hedgesFor(%s) error = %v; want nil", symbol, err)
	}
	return hs, tl
}

func bySource(hs []hedge, symbol string) *hedge {
	for i := range hs {
		if hs[i].proposal.SourceSymbol == symbol {
			return &hs[i]
		}
	}
	return nil
}

func TestHedgesFor_Injection(t *testing.T) {
	t.Parallel()

	w := newWorld(t)
	hs, _ := w.hedgesFor(t, domain.AntidoteRequest{Mode: domain.ModeCashInjection}, "GLD")
	if len(hs) != 1 || hs[0].proposal.SourceKind != domain.SourceNewMoney || hs[0].proposal.Partial {
		t.Fatalf("hedgesFor(GLD, injection) = %+v; want one complete hedge from new money", hs)
	}
	if !hs[0].proposal.AmountUSD.Equal(dec("560.75")) {
		t.Errorf("hedgesFor(GLD, injection) amount = %s; want 560.75", hs[0].proposal.AmountUSD)
	}
}

// Nothing to spend: a budget of zero is a real cap, so there is no hedge.
func TestHedgesFor_InjectionWithABudgetOfZero(t *testing.T) {
	t.Parallel()

	w := newWorld(t)
	zero := decimal.Zero
	hs, tl := w.hedgesFor(t, domain.AntidoteRequest{Mode: domain.ModeCashInjection, MaxBudgetUSD: &zero}, "GLD")
	if len(hs) != 0 || tl.nothingToSpend != 1 {
		t.Errorf("hedgesFor(budget 0) = %d hedges, tally %+v; want none and nothingToSpend 1", len(hs), tl)
	}
}

// By hand: GLD needs 0.2899 of NVDA (29 steps), but 29% of 1000 is 290 and
// whole units of a 100 USD asset only sell 200, which is not enough. The first
// step whose rounded trade reaches tau is 30%: 300, three whole units.
// Dollar cash is the other source. It can give 100% (500) and still falls short.
func TestHedgesFor_SwapWalksStepsUntilTheRoundedTradeReachesTau(t *testing.T) {
	t.Parallel()

	w := newWorld(t)
	hs, _ := w.hedgesFor(t, domain.AntidoteRequest{Mode: domain.ModeZeroCashSwap}, "GLD")
	if len(hs) != 2 {
		t.Fatalf("hedgesFor(GLD, swap) = %d hedges; want 2 (cash and NVDA)", len(hs))
	}
	nvda := bySource(hs, "NVDA")
	if nvda == nil || nvda.proposal.Partial || !nvda.proposal.SellQuantity.Equal(dec("3")) || !nvda.proposal.AmountUSD.Equal(dec("300")) {
		t.Fatalf("NVDA hedge = %+v; want a complete swap selling 3 units for 300 USD", nvda)
	}
	cash := bySource(hs, domain.SymbolCashUSD)
	if cash == nil || !cash.proposal.Partial || !cash.fromCash || !cash.proposal.AmountUSD.Equal(dec("500")) {
		t.Fatalf("cash hedge = %+v; want a partial swap of all 500 USD", cash)
	}
}

// With a quote the buy side is whole units too. 300 USD at 70 USD buys 4 units
// (280) and leaves 20 as cash, which still reaches tau.
func TestHedgesFor_SwapBuysWholeUnitsWithAQuote(t *testing.T) {
	t.Parallel()

	w := newWorld(t)
	req := domain.AntidoteRequest{Mode: domain.ModeZeroCashSwap,
		Quotes: []domain.Quote{{Symbol: "GLD", Price: dec("70"), Currency: domain.USD}}}
	hs, _ := w.hedgesFor(t, req, "GLD")
	nvda := bySource(hs, "NVDA")
	if nvda == nil {
		t.Fatalf("hedgesFor(GLD, swap, quote) = %+v; want a hedge from NVDA", hs)
	}
	pr := nvda.proposal
	if !pr.SellQuantity.Equal(dec("3")) || !pr.EstimatedQuantity.Equal(dec("4")) || !pr.ResidualAmount.Equal(dec("20")) || pr.QuantityRequiresQuote {
		t.Errorf("NVDA hedge sells %s, buys %s, residual %s, requires quote %v; want 3, 4, 20, false",
			pr.SellQuantity, pr.EstimatedQuantity, pr.ResidualAmount, pr.QuantityRequiresQuote)
	}
}

// An asset that does not return more than tau in the worst scenario is not a hedge.
func TestHedgesFor_AssetThatCannotReachTau(t *testing.T) {
	t.Parallel()

	w := newWorld(t)
	hs, tl := w.hedgesFor(t, domain.AntidoteRequest{Mode: domain.ModeCashInjection}, "NVDA")
	if len(hs) != 0 || tl.cannotReachTau != 1 {
		t.Errorf("hedgesFor(NVDA, injection) = %d hedges, tally %+v; want none and cannotReachTau 1", len(hs), tl)
	}
}

// Selling NVDA to buy NVDA is not a swap, and the cash cannot help an asset
// that returns less than cash does.
func TestHedgesFor_SwapSkipsTheSameSymbol(t *testing.T) {
	t.Parallel()

	w := newWorld(t)
	hs, tl := w.hedgesFor(t, domain.AntidoteRequest{Mode: domain.ModeZeroCashSwap}, "NVDA")
	if len(hs) != 0 || tl.cannotReachTau != 1 {
		t.Errorf("hedgesFor(NVDA, swap) = %d hedges, tally %+v; want none: one source skipped, the other cannot reach tau", len(hs), tl)
	}
}

// PESO would fix the crash and break the second scenario. The guard stops it,
// and the tally says why.
func TestHedgesFor_GuardRejectionIsCounted(t *testing.T) {
	t.Parallel()

	w := newWorld(t)
	hs, tl := w.hedgesFor(t, domain.AntidoteRequest{Mode: domain.ModeCashInjection}, "PESO")
	if len(hs) != 0 || tl.hurtsAnother != 1 {
		t.Errorf("hedgesFor(PESO, injection) = %d hedges, tally %+v; want none and hurtsAnother 1", len(hs), tl)
	}
}
