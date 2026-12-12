package antidote

import (
	"testing"

	"github.com/shopspring/decimal"

	"github.com/tizianno/chaos-iol/internal/domain"
	"github.com/tizianno/chaos-iol/internal/engine"
)

func price(s string) *decimal.Decimal { p := dec(s); return &p }

func sumOf(trades []engine.Trade) decimal.Decimal {
	var total decimal.Decimal
	for _, t := range trades {
		total = total.Add(t.DeltaUSD)
	}
	return total
}

func tradeOf(trades []engine.Trade, symbol string) decimal.Decimal {
	for _, t := range trades {
		if t.Symbol == symbol {
			return t.DeltaUSD
		}
	}
	return decimal.Zero
}

// New money: 923.08 at 10 USD a unit buys 92 units for 920, and only 920 enters
// the portfolio. The 3.08 left over is not invested.
func TestExecute_NewMoney(t *testing.T) {
	t.Parallel()

	got, ok := execute("GLD", source{kind: domain.SourceNewMoney}, dec("923.08"), price("10"))
	if !ok || !got.buyQuantity.Equal(dec("92")) || !got.spent.Equal(dec("920")) || !got.residual.Equal(dec("3.08")) {
		t.Fatalf("execute() = %s units, spent %s, residual %s, ok %v; want 92 units, 920, 3.08", got.buyQuantity, got.spent, got.residual, ok)
	}
	if len(got.trades) != 1 || !tradeOf(got.trades, "GLD").Equal(dec("920")) {
		t.Errorf("execute() trades = %+v; want only +920 of GLD (V0 grows by what was spent)", got.trades)
	}
}

func TestExecute_NoQuoteKeepsTheAmountAndSaysSo(t *testing.T) {
	t.Parallel()

	got, ok := execute("GLD", source{kind: domain.SourceNewMoney}, dec("923.08"), nil)
	if !ok || !got.needsQuote || !got.buyQuantity.IsZero() || !tradeOf(got.trades, "GLD").Equal(dec("923.08")) {
		t.Errorf("execute(no quote) = needsQuote %v, units %s, trade %s; want needsQuote, 0 units, +923.08", got.needsQuote, got.buyQuantity, tradeOf(got.trades, "GLD"))
	}
}

// A cash source only gives up what was spent, so the leftover stays in the line.
func TestExecute_CashSource(t *testing.T) {
	t.Parallel()

	got, ok := execute("GLD", source{kind: domain.SourceCash, symbol: domain.SymbolCashUSD}, dec("253"), price("10"))
	if !ok || !got.spent.Equal(dec("250")) || !got.residual.Equal(dec("3")) {
		t.Fatalf("execute() spent %s, residual %s, ok %v; want 250 and 3", got.spent, got.residual, ok)
	}
	if !tradeOf(got.trades, domain.SymbolCashUSD).Equal(dec("-250")) || !tradeOf(got.trades, "GLD").Equal(dec("250")) {
		t.Errorf("execute() trades = %+v; want -250 of cash and +250 of GLD", got.trades)
	}
	if !sumOf(got.trades).IsZero() {
		t.Errorf("execute() trades add up to %s; want 0 so V0 does not change", sumOf(got.trades))
	}
}

// By hand: a position worth 200 USD a unit, 250 to raise. It sells 1 unit
// (200), buys Floor(200 / 30) = 6 units for 180, and the 20 left goes to
// CASH_USD. The trades add up to zero, so V0 does not change.
func TestExecute_PositionSource(t *testing.T) {
	t.Parallel()

	src := source{kind: domain.SourcePosition, symbol: "NVDA", unitPriceUSD: dec("200")}
	got, ok := execute("GLD", src, dec("250"), price("30"))
	if !ok {
		t.Fatal("execute() ok = false; want a trade")
	}
	if !got.sellQuantity.Equal(dec("1")) || !got.buyQuantity.Equal(dec("6")) || !got.spent.Equal(dec("180")) || !got.residual.Equal(dec("20")) {
		t.Errorf("execute() sells %s, buys %s for %s, residual %s; want 1, 6, 180, 20", got.sellQuantity, got.buyQuantity, got.spent, got.residual)
	}
	if !tradeOf(got.trades, "NVDA").Equal(dec("-200")) || !tradeOf(got.trades, domain.SymbolCashUSD).Equal(dec("20")) {
		t.Errorf("execute() trades = %+v; want -200 of NVDA, +180 of GLD, +20 of CASH_USD", got.trades)
	}
	if !sumOf(got.trades).IsZero() {
		t.Errorf("execute() trades add up to %s; want 0", sumOf(got.trades))
	}
}

// With no quote the sell side is still whole units, because the position's own
// price is known. The whole proceeds go into the buy.
func TestExecute_PositionSourceWithoutQuote(t *testing.T) {
	t.Parallel()

	src := source{kind: domain.SourcePosition, symbol: "NVDA", unitPriceUSD: dec("200")}
	got, ok := execute("GLD", src, dec("250"), nil)
	if !ok || !got.needsQuote || !got.sellQuantity.Equal(dec("1")) || !tradeOf(got.trades, "GLD").Equal(dec("200")) {
		t.Errorf("execute(no quote) = sells %s, needsQuote %v, GLD %s, ok %v; want sell 1, needsQuote, +200", got.sellQuantity, got.needsQuote, tradeOf(got.trades, "GLD"), ok)
	}
}

// Rounding that leaves nothing to trade is not a trade.
func TestExecute_RejectsWhenNoWholeUnitFits(t *testing.T) {
	t.Parallel()

	if _, ok := execute("GLD", source{kind: domain.SourceNewMoney}, dec("5"), price("10")); ok {
		t.Error("execute(5 at a price of 10) ok = true; want false: not even one unit")
	}
	src := source{kind: domain.SourcePosition, symbol: "NVDA", unitPriceUSD: dec("200")}
	if _, ok := execute("GLD", src, dec("150"), price("10")); ok {
		t.Error("execute(sell 150 of a 200 unit) ok = true; want false: not even one unit to sell")
	}
}
