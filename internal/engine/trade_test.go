package engine

import (
	"slices"
	"testing"

	"github.com/shopspring/decimal"
)

func tradeBook() book {
	b := testBook(
		line("CASH_ARS", "ARS", "100", "125000", nil),
		line("CASH_USD", "USD", "50", "62500", nil),
		line("GLD", "USD", "1000", "1250000", nil),
		line("NVDA", "USD", "1920", "2400000", nil),
	)
	b.fx = dec("1250")
	return b
}

func values(b book) map[string]string {
	out := make(map[string]string, len(b.holdings))
	for _, h := range b.holdings {
		out[h.symbol] = h.valueUSD.String() + "/" + h.valueARS.String()
	}
	return out
}

// Buying 500 USD of GLD with the dollar cash empties the cash line and grows
// GLD. The total does not change, because the cash only moved.
func TestApply_SwapFromCash(t *testing.T) {
	t.Parallel()

	b := tradeBook()
	got, err := b.apply([]Trade{{"GLD", dec("500")}, {"CASH_USD", dec("-50")}, {"CASH_ARS", dec("-50")}}, fakeResolver{})
	if err != nil {
		t.Fatalf("apply() error = %v; want nil", err)
	}
	want := map[string]string{"CASH_ARS": "50/62500", "GLD": "1500/1875000", "NVDA": "1920/2400000"}
	for symbol, w := range want {
		if values(got)[symbol] != w {
			t.Errorf("apply() %s = %s; want %s", symbol, values(got)[symbol], w)
		}
	}
	if _, held := values(got)["CASH_USD"]; held {
		t.Error("apply() kept CASH_USD at zero; want the line removed")
	}
	if !got.totalUSD.Equal(dec("3470")) || !got.totalARS.Equal(dec("4337500")) {
		t.Errorf("apply() totals = %s USD %s ARS; want 3470 USD 4337500 ARS", got.totalUSD, got.totalARS)
	}
	if !b.totalUSD.Equal(dec("3070")) || len(b.holdings) != 4 {
		t.Errorf("apply() changed the original book: %s USD, %d holdings", b.totalUSD, len(b.holdings))
	}
}

func TestApply_AddsASymbolTheBookDidNotHold(t *testing.T) {
	t.Parallel()

	got, err := tradeBook().apply([]Trade{{"XLP", dec("100")}, {"XLP", dec("20")}}, fakeResolver{})
	if err != nil {
		t.Fatalf("apply() error = %v; want nil", err)
	}
	if values(got)["XLP"] != "120/150000" {
		t.Errorf("apply() XLP = %s; want 120/150000 (two trades added up)", values(got)["XLP"])
	}
	symbols := make([]string, 0, len(got.holdings))
	for _, h := range got.holdings {
		symbols = append(symbols, h.symbol)
	}
	if len(symbols) != 5 || !slices.IsSorted(symbols) {
		t.Errorf("apply() holdings = %v; want them sorted by symbol", symbols)
	}
}

func TestApply_RejectsSellingMoreThanHeld(t *testing.T) {
	t.Parallel()

	for name, trades := range map[string][]Trade{
		"more than held":     {{"CASH_USD", decimal.RequireFromString("-50.01")}},
		"something not held": {{"XLP", decimal.RequireFromString("-1")}},
	} {
		if _, err := tradeBook().apply(trades, fakeResolver{}); err == nil {
			t.Errorf("apply(%s) error = nil; want an error", name)
		}
	}
}
