package domain

import (
	"fmt"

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
