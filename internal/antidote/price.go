package antidote

import (
	"github.com/shopspring/decimal"

	"github.com/tizianno/chaos-iol/internal/domain"
)

// priceDecimals is the number of decimal places kept when a price is divided.
const priceDecimals = 12

// quotePriceUSD returns the quoted price of one unit of symbol in USD, or nil
// when the request has no quote for it. Quote symbols are already normalized.
// A price in pesos is converted with the CCL rate, once, here.
func quotePriceUSD(quotes []domain.Quote, symbol string, fx decimal.Decimal) (*decimal.Decimal, error) {
	for _, q := range quotes {
		if q.Symbol != symbol {
			continue
		}
		usd, err := domain.Convert(domain.Money{Amount: q.Price, Currency: q.Currency}, domain.USD, fx)
		if err != nil {
			return nil, err
		}
		return &usd.Amount, nil
	}
	return nil, nil
}

// positionUnitPriceUSD is what one unit of a position is worth in USD:
// MarketValue / Quantity, with the value converted first.
func positionUnitPriceUSD(p domain.Position, fx decimal.Decimal) (decimal.Decimal, error) {
	value, err := domain.Convert(domain.Money{Amount: p.MarketValue, Currency: p.Currency}, domain.USD, fx)
	if err != nil {
		return decimal.Decimal{}, err
	}
	return value.Amount.DivRound(p.Quantity, priceDecimals), nil
}
