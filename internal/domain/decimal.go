package domain

import (
	"fmt"
	"math"

	"github.com/shopspring/decimal"
)

// CheckDecimal rejects an external decimal that is too large or too precise
// to do arithmetic on. Call it on every untrusted decimal before any math.
//
// The exponent is checked first on purpose: a value like "1e10000000" is a
// few bytes long, and comparing it with the maximum makes decimal expand
// millions of digits. The offending value is never printed for the same reason.
func CheckDecimal(field string, d decimal.Decimal) error {
	if exp := d.Exponent(); exp < DecimalExpMin || exp > DecimalExpMax {
		return &FieldError{
			Field:  field,
			Value:  fmt.Sprintf("exponent %d", exp),
			Reason: fmt.Sprintf("exponent must be between %d and %d", DecimalExpMin, DecimalExpMax),
		}
	}
	if d.Abs().Cmp(decimal.New(1, DecimalExpMax)) > 0 {
		return &FieldError{
			Field:  field,
			Value:  d.String(),
			Reason: fmt.Sprintf("absolute value must be at most 1e%d", DecimalExpMax),
		}
	}
	return nil
}

// ToFloat converts a decimal to float64 for ratio math. The input must already
// have passed CheckDecimal, so it always fits. The closest float is what we
// want, so the exactness flag is ignored.
func ToFloat(d decimal.Decimal) float64 {
	f, _ := d.Float64()
	return f
}

// FromFloat converts a computed float back to a decimal. It is the one place
// where a NaN or Inf result is stopped before it can reach an output.
func FromFloat(f float64) (decimal.Decimal, error) {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return decimal.Decimal{}, ErrNonFinite
	}
	return decimal.NewFromFloat(f), nil
}
