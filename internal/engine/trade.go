package engine

import (
	"fmt"
	"slices"
	"strings"

	"github.com/shopspring/decimal"
)

// Trade changes the value of one holding by an amount in USD. A positive
// amount buys and a negative amount sells. Symbols are already normalized.
type Trade struct {
	Symbol   string
	DeltaUSD decimal.Decimal
}

// apply returns a copy of the book with the trades applied, and leaves the
// original as it was. Trades on the same symbol are added up first.
//
// A holding that reaches exactly zero disappears. Selling more than a holding
// is worth is an error, because the optimizer never sizes a trade that way.
// A symbol the book does not hold is created from its profile, which is how a
// hedge or a cash line that the portfolio did not have is added.
func (b book) apply(trades []Trade, resolver ProfileResolver) (book, error) {
	delta := make(map[string]decimal.Decimal, len(trades))
	for _, t := range trades {
		delta[t.Symbol] = delta[t.Symbol].Add(t.DeltaUSD)
	}

	out := book{fx: b.fx, holdings: make([]holding, 0, len(b.holdings)+len(delta))}
	for _, h := range b.holdings {
		d, traded := delta[h.symbol]
		if !traded {
			out.holdings = append(out.holdings, h)
			continue
		}
		delete(delta, h.symbol)
		h.valueUSD = h.valueUSD.Add(d)
		h.valueARS = h.valueARS.Add(d.Mul(b.fx))
		switch {
		case h.valueUSD.IsNegative():
			return book{}, fmt.Errorf("cannot sell %s USD of %s: only %s USD is held", d.Neg(), h.symbol, h.valueUSD.Sub(d))
		case h.valueUSD.IsZero():
			continue
		}
		out.holdings = append(out.holdings, h)
	}
	// Whatever is left in delta is a symbol the book did not hold.
	for symbol, d := range delta {
		if !d.IsPositive() {
			if d.IsZero() {
				continue
			}
			return book{}, fmt.Errorf("cannot sell %s USD of %s: it is not held", d.Neg(), symbol)
		}
		out.holdings = append(out.holdings, holding{
			symbol:   symbol,
			profile:  resolver.Resolve(symbol),
			valueUSD: d,
			valueARS: d.Mul(b.fx),
		})
	}

	slices.SortFunc(out.holdings, func(x, y holding) int { return strings.Compare(x.symbol, y.symbol) })
	for _, h := range out.holdings {
		out.totalUSD = out.totalUSD.Add(h.valueUSD)
		out.totalARS = out.totalARS.Add(h.valueARS)
	}
	return out, nil
}
