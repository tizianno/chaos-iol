package antidote

import (
	"math"
	"testing"

	"github.com/shopspring/decimal"
)

const epsilon = 1e-9

func near(got, want float64) bool { return math.Abs(got-want) <= epsilon }

func dec(s string) decimal.Decimal { return decimal.RequireFromString(s) }

// drawdownAfterInjection is the drawdown once amount of an asset returning ra
// has been added to a portfolio worth v0 that loses dV.
func drawdownAfterInjection(v0, dV, ra float64, amount decimal.Decimal) float64 {
	c, _ := amount.Float64()
	return (dV + c*ra) / (v0 + c)
}

// By hand: V0 = 1000, dV = -200, tau = -0.08, r_a = 0.05.
// C = (-80 + 200) / 0.13 = 923.08, and after the trade
// (-200 + 923.08 * 0.05) / 1923.08 = -0.08.
func TestSizeInjection(t *testing.T) {
	t.Parallel()

	got, ok, err := sizeInjection(1000, -200, -0.08, 0.05, nil)
	if err != nil || !ok {
		t.Fatalf("sizeInjection() = ok %v, error %v; want a valid size", ok, err)
	}
	if c, _ := got.amount.Float64(); math.Abs(c-923.08) > 0.005 {
		t.Errorf("sizeInjection() amount = %s; want 923.08", got.amount)
	}
	if got.partial {
		t.Error("sizeInjection() partial = true with no budget; want false")
	}
	if dd := drawdownAfterInjection(1000, -200, 0.05, got.amount); !near(dd, -0.08) {
		t.Errorf("drawdown after the injection = %v; want -0.08", dd)
	}
}

func TestSizeInjection_Budget(t *testing.T) {
	t.Parallel()

	small, big := dec("500"), dec("2000")

	// Capped at 500: (-200 + 500*0.05) / 1500 = -0.11667, short of -0.08.
	got, ok, err := sizeInjection(1000, -200, -0.08, 0.05, &small)
	if err != nil || !ok || !got.partial || !got.amount.Equal(small) {
		t.Errorf("sizeInjection(budget 500) = %s, partial %v, ok %v, error %v; want 500, partial, ok", got.amount, got.partial, ok, err)
	}
	if dd := drawdownAfterInjection(1000, -200, 0.05, got.amount); !near(dd, -175.0/1500) {
		t.Errorf("drawdown after the capped injection = %v; want %v", dd, -175.0/1500)
	}

	// A budget above C changes nothing.
	got, _, _ = sizeInjection(1000, -200, -0.08, 0.05, &big)
	if got.partial || got.amount.GreaterThan(big) {
		t.Errorf("sizeInjection(budget 2000) = %s, partial %v; want the full 923.08 and not partial", got.amount, got.partial)
	}

	// A budget of zero is a real cap: nothing can be spent.
	zero := decimal.Zero
	got, _, _ = sizeInjection(1000, -200, -0.08, 0.05, &zero)
	if !got.partial || !got.amount.IsZero() {
		t.Errorf("sizeInjection(budget 0) = %s, partial %v; want 0 and partial", got.amount, got.partial)
	}
}

// An asset that does not return more than tau in the worst scenario can never
// lift the portfolio to tau, however much of it is bought.
func TestSizeInjection_AssetThatCannotReachTau(t *testing.T) {
	t.Parallel()

	for _, ra := range []float64{-0.08, -0.10, -0.30} {
		if _, ok, err := sizeInjection(1000, -200, -0.08, ra, nil); ok || err != nil {
			t.Errorf("sizeInjection(r_a=%v) = ok %v, error %v; want not viable", ra, ok, err)
		}
	}
}

// drawdownAfterSwap is the drawdown once amount moves from a source returning
// rsrc into an asset returning ra. V0 does not change.
func drawdownAfterSwap(v0, dV, ra, rsrc float64, amount decimal.Decimal) float64 {
	m, _ := amount.Float64()
	return (dV + m*(ra-rsrc)) / v0
}

// By hand: V0 = 1000, dV = -200, a 500 source at -0.30, an asset at +0.05.
// x_min = 120 / (500 * 0.35) = 0.686, above the 0.50 cap. So it sells 250 and
// ends at (-200 + 250 * 0.35) / 1000 = -0.1125, short of -0.08.
func TestSizeSwap_PartialAtTheCap(t *testing.T) {
	t.Parallel()

	got, ok := sizeSwap(1000, -200, -0.08, 0.05, -0.30, dec("500"), SwapMaxFraction, nil)
	if !ok {
		t.Fatal("sizeSwap() ok = false; want a size")
	}
	if got.steps != 50 || !got.amount.Equal(dec("250")) || !got.partial {
		t.Errorf("sizeSwap() = %d steps, %s, partial %v; want 50 steps, 250, partial", got.steps, got.amount, got.partial)
	}
	if dd := drawdownAfterSwap(1000, -200, 0.05, -0.30, got.amount); !near(dd, -0.1125) {
		t.Errorf("drawdown after the swap = %v; want -0.1125", dd)
	}
}

// With dV = -100 it takes 20 / 175 = 0.114, so 12 steps. Eleven steps would
// end at -0.08075, which is below -0.08, so 12 is the first that reaches it.
func TestSizeSwap_FirstStepThatReachesTau(t *testing.T) {
	t.Parallel()

	got, ok := sizeSwap(1000, -100, -0.08, 0.05, -0.30, dec("500"), SwapMaxFraction, nil)
	if !ok || got.steps != 12 || !got.amount.Equal(dec("60")) || got.partial {
		t.Fatalf("sizeSwap() = %d steps, %s, partial %v, ok %v; want 12 steps, 60, not partial", got.steps, got.amount, got.partial, ok)
	}
	if dd := drawdownAfterSwap(1000, -100, 0.05, -0.30, got.amount); dd < -0.08 {
		t.Errorf("drawdown after the swap = %v; want at least -0.08", dd)
	}
	if dd := drawdownAfterSwap(1000, -100, 0.05, -0.30, dec("55")); dd >= -0.08 {
		t.Errorf("drawdown with 11 steps = %v; want it below -0.08, so 12 is the minimum", dd)
	}
}

// Idle cash can be sold in full, so the same need is met without hitting a cap.
func TestSizeSwap_CashCanBeSoldInFull(t *testing.T) {
	t.Parallel()

	got, ok := sizeSwap(1000, -200, -0.08, 0.05, -0.30, dec("500"), SwapMaxFractionCash, nil)
	if !ok || got.steps != 69 || got.partial {
		t.Errorf("sizeSwap(cash) = %d steps, partial %v, ok %v; want 69 steps (0.686 rounded up), not partial", got.steps, got.partial, ok)
	}
}

func TestSizeSwap_Budget(t *testing.T) {
	t.Parallel()

	// 12 steps need 60, but 40 buys only 8 steps of 5 each: partial at 40.
	forty := dec("40")
	got, _ := sizeSwap(1000, -100, -0.08, 0.05, -0.30, dec("500"), SwapMaxFraction, &forty)
	if got.steps != 8 || !got.amount.Equal(dec("40")) || !got.partial {
		t.Errorf("sizeSwap(budget 40) = %d steps, %s, partial %v; want 8 steps, 40, partial", got.steps, got.amount, got.partial)
	}
	// A budget that covers it changes nothing.
	hundred := dec("100")
	got, _ = sizeSwap(1000, -100, -0.08, 0.05, -0.30, dec("500"), SwapMaxFraction, &hundred)
	if got.steps != 12 || got.partial {
		t.Errorf("sizeSwap(budget 100) = %d steps, partial %v; want 12 steps, not partial", got.steps, got.partial)
	}
	// A budget of zero leaves nothing to trade.
	zero := decimal.Zero
	got, _ = sizeSwap(1000, -100, -0.08, 0.05, -0.30, dec("500"), SwapMaxFraction, &zero)
	if got.steps != 0 || !got.amount.IsZero() || !got.partial {
		t.Errorf("sizeSwap(budget 0) = %d steps, %s, partial %v; want 0, 0, partial", got.steps, got.amount, got.partial)
	}
}

// Selling something that does not lose more than the asset cannot help.
func TestSizeSwap_NeedsTheAssetToBeatTheSource(t *testing.T) {
	t.Parallel()

	for _, ra := range []float64{-0.30, -0.35} {
		if _, ok := sizeSwap(1000, -200, -0.08, ra, -0.30, dec("500"), SwapMaxFraction, nil); ok {
			t.Errorf("sizeSwap(r_a=%v, r_src=-0.30) ok = true; want false", ra)
		}
	}
}
