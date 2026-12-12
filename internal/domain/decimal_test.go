package domain

import (
	"errors"
	"math"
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

// A NaN from a bad division must stop here instead of becoming "NaN" in JSON.
func TestFromFloat(t *testing.T) {
	t.Parallel()

	for _, in := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		if _, err := FromFloat(in); !errors.Is(err, ErrNonFinite) {
			t.Errorf("FromFloat(%v) error = %v; want ErrNonFinite", in, err)
		}
	}
	got, err := FromFloat(-0.1125)
	if err != nil {
		t.Fatalf("FromFloat(-0.1125) error = %v; want nil", err)
	}
	if want := decimal.RequireFromString("-0.1125"); !got.Equal(want) {
		t.Errorf("FromFloat(-0.1125) = %s; want %s", got, want)
	}
}
