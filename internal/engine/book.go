package engine

import (
	"fmt"
	"slices"
	"strings"

	"github.com/shopspring/decimal"

	"github.com/tizianno/chaos-iol/internal/domain"
)

// holding is one line of the working set: a position or a cash balance.
type holding struct {
	symbol   string
	profile  domain.AssetProfile
	valueUSD decimal.Decimal
	valueARS decimal.Decimal
}

// book is the valued working set a run works on. Holdings are sorted by
// symbol, so every sum over them has a fixed order.
type book struct {
	holdings []holding
	fx       decimal.Decimal // ARS per USD
	totalUSD decimal.Decimal
	totalARS decimal.Decimal
}

// newBook values every position and cash balance in both currencies and
// resolves each symbol to its profile. A position keeps its exact amount in
// its own currency, and the other currency comes from one Convert call.
func newBook(p domain.Portfolio, resolver ProfileResolver) (book, error) {
	b := book{fx: p.FXRateCCL, holdings: make([]holding, 0, len(p.Positions)+2)}
	for _, pos := range p.Positions {
		h, err := newHolding(pos.Symbol, pos.MarketValue, pos.Currency, p.FXRateCCL, resolver)
		if err != nil {
			return book{}, err
		}
		b.holdings = append(b.holdings, h)
	}
	for _, c := range []struct {
		symbol   string
		amount   decimal.Decimal
		currency domain.Currency
	}{
		{domain.SymbolCashARS, p.CashARS, domain.ARS},
		{domain.SymbolCashUSD, p.CashUSD, domain.USD},
	} {
		if c.amount.IsZero() {
			continue
		}
		h, err := newHolding(c.symbol, c.amount, c.currency, p.FXRateCCL, resolver)
		if err != nil {
			return book{}, err
		}
		b.holdings = append(b.holdings, h)
	}
	slices.SortFunc(b.holdings, func(x, y holding) int { return strings.Compare(x.symbol, y.symbol) })
	for _, h := range b.holdings {
		b.totalUSD = b.totalUSD.Add(h.valueUSD)
		b.totalARS = b.totalARS.Add(h.valueARS)
	}
	return b, nil
}

// newHolding values one amount given in currency, with the CCL rate.
func newHolding(symbol string, amount decimal.Decimal, currency domain.Currency, fx decimal.Decimal, resolver ProfileResolver) (holding, error) {
	h := holding{symbol: symbol, profile: resolver.Resolve(symbol)}
	other := domain.USD
	if currency == domain.USD {
		other = domain.ARS
	}
	converted, err := domain.Convert(domain.Money{Amount: amount, Currency: currency}, other, fx)
	if err != nil {
		return holding{}, fmt.Errorf("value %s: %w", symbol, err)
	}
	if currency == domain.USD {
		h.valueUSD, h.valueARS = amount, converted.Amount
	} else {
		h.valueARS, h.valueUSD = amount, converted.Amount
	}
	return h, nil
}
