package domain

import (
	"fmt"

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

// NewPortfolio validates a raw portfolio once at the trust boundary and
// returns it with normalized symbols. Inner packages trust the result and do
// not check these rules again.
func NewPortfolio(raw RawPortfolio) (Portfolio, error) {
	if len(raw.Positions) > MaxPositions {
		return Portfolio{}, fmt.Errorf("%w: %d positions, at most %d", ErrLimitExceeded, len(raw.Positions), MaxPositions)
	}
	if len(raw.Positions) == 0 && raw.CashARS.IsZero() && raw.CashUSD.IsZero() {
		return Portfolio{}, ErrEmptyPortfolio
	}
	if err := CheckDecimal("fx_rate_ccl", raw.FXRateCCL); err != nil {
		return Portfolio{}, err
	}
	if !raw.FXRateCCL.IsPositive() {
		return Portfolio{}, ErrInvalidFX
	}
	if err := checkAmount("cash_ars", raw.CashARS, true); err != nil {
		return Portfolio{}, err
	}
	if err := checkAmount("cash_usd", raw.CashUSD, true); err != nil {
		return Portfolio{}, err
	}

	seen := make(map[string]struct{}, len(raw.Positions))
	positions := make([]Position, 0, len(raw.Positions))
	for i, p := range raw.Positions {
		field := fmt.Sprintf("positions[%d]", i)
		symbol := NormalizeSymbol(p.Symbol)
		switch {
		case symbol == "":
			return Portfolio{}, &FieldError{Field: field + ".symbol", Value: p.Symbol, Reason: "must not be empty"}
		case symbol == SymbolCashARS || symbol == SymbolCashUSD:
			return Portfolio{}, &FieldError{Field: field + ".symbol", Value: symbol, Reason: "reserved name; send cash in cash_ars or cash_usd"}
		}
		if _, dup := seen[symbol]; dup {
			return Portfolio{}, &FieldError{Field: field + ".symbol", Value: symbol, Reason: "duplicate after normalization; merge both lines into one position"}
		}
		seen[symbol] = struct{}{}
		if p.Currency != ARS && p.Currency != USD {
			return Portfolio{}, &FieldError{Field: field + ".currency", Value: string(p.Currency), Reason: "must be ARS or USD"}
		}
		if err := checkAmount(field+".quantity", p.Quantity, false); err != nil {
			return Portfolio{}, err
		}
		if err := checkAmount(field+".market_value", p.MarketValue, false); err != nil {
			return Portfolio{}, err
		}
		positions = append(positions, Position{Symbol: symbol, Quantity: p.Quantity, MarketValue: p.MarketValue, Currency: p.Currency})
	}
	return Portfolio{Positions: positions, CashARS: raw.CashARS, CashUSD: raw.CashUSD, FXRateCCL: raw.FXRateCCL}, nil
}

// checkAmount bounds an external decimal and checks its sign. A zero is only
// accepted when allowZero is true (cash can be zero, a position cannot).
func checkAmount(field string, d decimal.Decimal, allowZero bool) error {
	if err := CheckDecimal(field, d); err != nil {
		return err
	}
	if allowZero && d.IsNegative() {
		return &FieldError{Field: field, Value: d.String(), Reason: "must not be negative"}
	}
	if !allowZero && !d.IsPositive() {
		return &FieldError{Field: field, Value: d.String(), Reason: "must be greater than zero; omit zero-value positions"}
	}
	return nil
}
