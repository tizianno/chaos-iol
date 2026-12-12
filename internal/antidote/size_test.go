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
