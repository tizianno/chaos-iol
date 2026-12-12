package antidote

import (
	"github.com/shopspring/decimal"

	"github.com/tizianno/chaos-iol/internal/domain"
	"github.com/tizianno/chaos-iol/internal/engine"
)

// source says where the money of a hedge comes from.
type source struct {
	kind   domain.SourceKind // new money, an idle cash line, or a position
	symbol string            // the cash line or the position; empty for new money
	// unitPriceUSD is what one unit of a position is worth in USD
	// (MarketValue / Quantity). Only a position source has one.
	unitPriceUSD decimal.Decimal
}

// executed is a hedge rounded to whole units, as the user could place it.
// Everything the guard checks and everything reported comes from this, never
// from the unrounded size.
type executed struct {
	trades       []engine.Trade
	spent        decimal.Decimal // USD put into the antidote
	buyQuantity  decimal.Decimal
	buyPriceUSD  decimal.Decimal
	residual     decimal.Decimal // USD left over from flooring
	sellQuantity decimal.Decimal // position sources only
	sellPriceUSD decimal.Decimal
	needsQuote   bool // true when there was no quote, so the units are unknown
}

// execute rounds a sized hedge to whole units and builds the trades.
//
//   - Selling a position: sell Floor(amount / unit price) units. The proceeds
//     are what pays for the buy.
//   - Buying with a quote: buy Floor(proceeds / price) units. The money left
//     over is the residual.
//   - Buying with no quote (priceUSD is nil): keep the amount as it is and say
//     that the units need a quote.
//
// Value is conserved. A swap from a position puts the residual in CASH_USD, so
// V0 does not change. A swap from a cash line only takes out what was spent, so
// the residual never leaves that line. New money adds only what was spent, so
// V0 grows by exactly that.
//
// It returns false when rounding leaves nothing to trade: no whole unit to
// sell, or none to buy.
func execute(antidote string, src source, amount decimal.Decimal, priceUSD *decimal.Decimal) (executed, bool) {
	var ex executed
	proceeds := amount
	if src.kind == domain.SourcePosition {
		units, _ := amount.QuoRem(src.unitPriceUSD, 0) // whole units, rounded down
		if !units.IsPositive() {
			return executed{}, false
		}
		ex.sellQuantity, ex.sellPriceUSD = units, src.unitPriceUSD
		proceeds = units.Mul(src.unitPriceUSD)
	}

	ex.spent = proceeds
	if priceUSD == nil {
		ex.needsQuote = true
	} else {
		units, _ := proceeds.QuoRem(*priceUSD, 0)
		if !units.IsPositive() {
			return executed{}, false
		}
		ex.buyQuantity, ex.buyPriceUSD = units, *priceUSD
		ex.spent = units.Mul(*priceUSD)
		ex.residual = proceeds.Sub(ex.spent)
	}

	switch src.kind {
	case domain.SourceCash:
		ex.trades = []engine.Trade{{Symbol: src.symbol, DeltaUSD: ex.spent.Neg()}, {Symbol: antidote, DeltaUSD: ex.spent}}
	case domain.SourcePosition:
		ex.trades = []engine.Trade{{Symbol: src.symbol, DeltaUSD: proceeds.Neg()}, {Symbol: antidote, DeltaUSD: ex.spent}}
		if ex.residual.IsPositive() {
			ex.trades = append(ex.trades, engine.Trade{Symbol: domain.SymbolCashUSD, DeltaUSD: ex.residual})
		}
	default:
		ex.trades = []engine.Trade{{Symbol: antidote, DeltaUSD: ex.spent}}
	}
	return ex, true
}
