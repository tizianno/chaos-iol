package domain

import (
	"errors"

	"github.com/shopspring/decimal"
)

// Request and decimal limits. Decimal bounds are checked before
// any arithmetic to avoid huge allocations on inputs like "1e10000000".
const (
	MaxPositions  = 200
	MaxScenarios  = 32
	MaxQuotes     = 50
	DecimalExpMin = -12
	DecimalExpMax = 15
)

// Position is one holding. Currency is the valuation currency, not the
// economic one.
type Position struct {
	Symbol      string          `json:"symbol"`
	Quantity    decimal.Decimal `json:"quantity"`
	MarketValue decimal.Decimal `json:"market_value"`
	Currency    Currency        `json:"currency"`
}

// RawPortfolio is the untrusted wire form of a portfolio.
type RawPortfolio struct {
	Positions []Position      `json:"positions"`
	CashARS   decimal.Decimal `json:"cash_ars"`
	CashUSD   decimal.Decimal `json:"cash_usd"`
	FXRateCCL decimal.Decimal `json:"fx_rate_ccl"`
}

// Portfolio is a portfolio that passed NewPortfolio. Inner packages trust it.
type Portfolio struct {
	Positions []Position
	CashARS   decimal.Decimal
	CashUSD   decimal.Decimal
	FXRateCCL decimal.Decimal
}

// Money is an amount with an explicit currency.
type Money struct {
	Amount   decimal.Decimal `json:"amount"`
	Currency Currency        `json:"currency"`
}

// NewPortfolio validates a raw portfolio once at the trust boundary.
func NewPortfolio(raw RawPortfolio) (Portfolio, error) {
	return Portfolio{}, errors.New("not implemented")
}

// NormalizeSymbol trims, uppercases, and strips one settlement suffix.
func NormalizeSymbol(symbol string) string {
	return ""
}

// Convert converts m to another currency with the CCL rate (ARS per USD).
func Convert(m Money, to Currency, rate decimal.Decimal) (Money, error) {
	return Money{}, errors.New("not implemented")
}

// ToFloat converts a decimal to float64, rejecting NaN and Inf.
func ToFloat(d decimal.Decimal) (float64, error) {
	return 0, errors.New("not implemented")
}
