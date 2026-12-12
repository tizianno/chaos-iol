package domain

import (
	"errors"
	"testing"

	"github.com/shopspring/decimal"
)

func money(amount string, c Currency) Money {
	return Money{Amount: decimal.RequireFromString(amount), Currency: c}
}

// A wrong direction or a missing rounding rule here moves every number.
func TestConvert(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		in   Money
		to   Currency
		rate string
		want Money
	}{
		{"ARS to USD divides by the rate", money("125000", ARS), USD, "1250", money("100", USD)},
		{"USD to ARS multiplies by the rate", money("100", USD), ARS, "1250.50", money("125050", ARS)},
		{"division is rounded to 12 places", money("100", ARS), USD, "3", money("33.333333333333", USD)},
		{"same currency is unchanged", money("42.5", USD), USD, "1762", money("42.5", USD)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := Convert(tt.in, tt.to, decimal.RequireFromString(tt.rate))
			if err != nil {
				t.Fatalf("Convert(%s %s -> %s, rate %s) error = %v; want nil", tt.in.Amount, tt.in.Currency, tt.to, tt.rate, err)
			}
			if got.Currency != tt.want.Currency || !got.Amount.Equal(tt.want.Amount) {
				t.Errorf("Convert(%s %s -> %s, rate %s) = %s %s; want %s %s",
					tt.in.Amount, tt.in.Currency, tt.to, tt.rate, got.Amount, got.Currency, tt.want.Amount, tt.want.Currency)
			}
		})
	}
}

func TestConvert_Errors(t *testing.T) {
	t.Parallel()

	var fe *FieldError
	if _, err := Convert(money("10", ARS), USD, decimal.Zero); !errors.Is(err, ErrInvalidFX) {
		t.Errorf("Convert with rate 0 error = %v; want ErrInvalidFX", err)
	}
	if _, err := Convert(money("10", ARS), USD, decimal.RequireFromString("-5")); !errors.Is(err, ErrInvalidFX) {
		t.Errorf("Convert with a negative rate error = %v; want ErrInvalidFX", err)
	}
	if _, err := Convert(money("10", "EUR"), USD, decimal.RequireFromString("1250")); !errors.As(err, &fe) {
		t.Errorf("Convert from EUR error = %v; want *FieldError", err)
	}
	if _, err := Convert(money("10", ARS), "EUR", decimal.RequireFromString("1250")); !errors.As(err, &fe) {
		t.Errorf("Convert to EUR error = %v; want *FieldError", err)
	}
}
