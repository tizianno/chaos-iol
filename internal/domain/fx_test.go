package domain

import (
	"errors"
	"testing"
)

func quote(symbol, price string, c Currency) Quote {
	return Quote{Symbol: symbol, Price: dec(price), Currency: c}
}

func TestImpliedCCL(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		ars  Quote
		usd  Quote
		want string
	}{
		{"AL30 over AL30C", quote("AL30", "75000", ARS), quote("AL30C", "60", USD), "1250"},
		{"symbols are normalized", quote("al30-ci", "75000", ARS), quote("AL30C-24H", "60", USD), "1250"},
		{"rounded to 4 decimals", quote("GD30", "1000", ARS), quote("GD30C", "3", USD), "333.3333"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := ImpliedCCL(tt.ars, tt.usd)
			if err != nil {
				t.Fatalf("ImpliedCCL(%s) error = %v; want nil", tt.name, err)
			}
			if want := dec(tt.want); !got.FXRateCCL.Equal(want) {
				t.Errorf("ImpliedCCL(%s) = %s; want %s", tt.name, got.FXRateCCL, want)
			}
			if len(got.Warnings) == 0 {
				t.Errorf("ImpliedCCL(%s) has no warnings; want the implied-rate notice", tt.name)
			}
		})
	}
}

// The D species is the MEP dollar. Using it would give a plausible but wrong
// rate, so it must fail loudly.
func TestImpliedCCL_Rejects(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		ars  Quote
		usd  Quote
	}{
		{"MEP species D", quote("AL30", "75000", ARS), quote("AL30D", "60", USD)},
		{"different bond", quote("AL30", "75000", ARS), quote("GD30C", "60", USD)},
		{"zero dollar price", quote("AL30", "75000", ARS), quote("AL30C", "0", USD)},
		{"zero peso price", quote("AL30", "0", ARS), quote("AL30C", "60", USD)},
		{"wrong peso currency", quote("AL30", "75000", USD), quote("AL30C", "60", USD)},
		{"wrong dollar currency", quote("AL30", "75000", ARS), quote("AL30C", "60", ARS)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := ImpliedCCL(tt.ars, tt.usd)
			var fe *FieldError
			if !errors.As(err, &fe) {
				t.Errorf("ImpliedCCL(%s) error = %v; want *FieldError", tt.name, err)
			}
		})
	}
}
