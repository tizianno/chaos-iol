package domain

import (
	"errors"
	"testing"

	"github.com/shopspring/decimal"
)

// The huge-exponent cases build the decimal directly: they are what a
// "1e10000000" string decodes to, and they must be rejected without math.
func TestCheckDecimal(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		in      decimal.Decimal
		wantErr bool
	}{
		{"typical price", decimal.RequireFromString("21500.50"), false},
		{"zero", decimal.Zero, false},
		{"negative at the limit", decimal.New(-1, 15), false},
		{"maximum exponent", decimal.New(1, 15), false},
		{"smallest allowed step", decimal.New(1, -12), false},
		{"just above the maximum", decimal.RequireFromString("1000000000000001"), true},
		{"exponent too large", decimal.New(1, 16), true},
		{"exponent far too large", decimal.New(1, 10_000_000), true},
		{"exponent too small", decimal.New(1, -13), true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := CheckDecimal("market_value", tt.in)
			if (err != nil) != tt.wantErr {
				t.Fatalf("CheckDecimal(%s) error = %v; wantErr %v", tt.name, err, tt.wantErr)
			}
			if err == nil {
				return
			}
			var fe *FieldError
			if !errors.As(err, &fe) || fe.Field != "market_value" {
				t.Errorf("CheckDecimal(%s) error = %v; want *FieldError for market_value", tt.name, err)
			}
		})
	}
}
