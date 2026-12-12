package domain

import "github.com/shopspring/decimal"

// fxPrecision is the number of decimal places kept when dividing ARS by the
// CCL rate. It matches DecimalExpMin, so results stay inside the input bounds.
const fxPrecision = -DecimalExpMin

// Convert converts m to another currency with the CCL rate (ARS per USD).
// Every ARS/USD conversion in the project goes through this function, so the
// rate is applied once and always in the right direction.
func Convert(m Money, to Currency, rate decimal.Decimal) (Money, error) {
	if m.Currency != ARS && m.Currency != USD {
		return Money{}, &FieldError{Field: "currency", Value: string(m.Currency), Reason: "must be ARS or USD"}
	}
	if to != ARS && to != USD {
		return Money{}, &FieldError{Field: "currency", Value: string(to), Reason: "must be ARS or USD"}
	}
	if !rate.IsPositive() {
		return Money{}, ErrInvalidFX
	}
	switch {
	case m.Currency == to:
		return m, nil
	case m.Currency == ARS:
		return Money{Amount: m.Amount.DivRound(rate, fxPrecision), Currency: USD}, nil
	default:
		return Money{Amount: m.Amount.Mul(rate), Currency: ARS}, nil
	}
}
