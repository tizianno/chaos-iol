package domain

import (
	"errors"
	"testing"

	"github.com/shopspring/decimal"
)

func dec(s string) decimal.Decimal { return decimal.RequireFromString(s) }

func pos(symbol, qty, value string, c Currency) Position {
	return Position{Symbol: symbol, Quantity: dec(qty), MarketValue: dec(value), Currency: c}
}

// Each rejected input would otherwise reach the math as a zero, a negative,
// or a value that blows up decimal arithmetic.
func TestNewPortfolio_Rejects(t *testing.T) {
	t.Parallel()

	fx := dec("1762")
	tests := []struct {
		name    string
		raw     RawPortfolio
		wantErr error // nil means any *FieldError
	}{
		{"no positions and no cash", RawPortfolio{FXRateCCL: fx}, ErrEmptyPortfolio},
		{"missing fx rate", RawPortfolio{CashUSD: dec("100")}, ErrInvalidFX},
		{"negative fx rate", RawPortfolio{CashUSD: dec("100"), FXRateCCL: dec("-1")}, ErrInvalidFX},
		{"negative cash", RawPortfolio{CashARS: dec("-5"), FXRateCCL: fx}, nil},
		{"zero quantity", RawPortfolio{Positions: []Position{pos("NVDA", "0", "100", USD)}, FXRateCCL: fx}, nil},
		{"zero market value", RawPortfolio{Positions: []Position{pos("NVDA", "1", "0", USD)}, FXRateCCL: fx}, nil},
		{"empty symbol", RawPortfolio{Positions: []Position{pos(" ", "1", "100", USD)}, FXRateCCL: fx}, nil},
		{"reserved cash symbol", RawPortfolio{Positions: []Position{pos("cash_usd", "1", "100", USD)}, FXRateCCL: fx}, nil},
		{"duplicate after normalization", RawPortfolio{Positions: []Position{pos("AL30", "1", "100", ARS), pos("al30-ci", "2", "200", ARS)}, FXRateCCL: fx}, nil},
		{"unsupported currency", RawPortfolio{Positions: []Position{pos("NVDA", "1", "100", "EUR")}, FXRateCCL: fx}, nil},
		{"exponent that would blow up math", RawPortfolio{Positions: []Position{{Symbol: "NVDA", Quantity: decimal.New(1, 10_000_000), MarketValue: dec("100"), Currency: USD}}, FXRateCCL: fx}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := NewPortfolio(tt.raw)
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Errorf("NewPortfolio(%s) error = %v; want %v", tt.name, err, tt.wantErr)
				}
				return
			}
			var fe *FieldError
			if !errors.As(err, &fe) {
				t.Errorf("NewPortfolio(%s) error = %v; want *FieldError", tt.name, err)
			}
		})
	}
}

func TestNewPortfolio_TooManyPositions(t *testing.T) {
	t.Parallel()

	raw := RawPortfolio{FXRateCCL: dec("1762"), Positions: make([]Position, MaxPositions+1)}
	if _, err := NewPortfolio(raw); !errors.Is(err, ErrLimitExceeded) {
		t.Errorf("NewPortfolio with %d positions error = %v; want ErrLimitExceeded", len(raw.Positions), err)
	}
}

func TestNewPortfolio_AcceptsAndNormalizes(t *testing.T) {
	t.Parallel()

	raw := RawPortfolio{
		Positions: []Position{pos("nvda-24h", "10", "2400", USD), pos("GGAL.BA", "5", "700000", ARS)},
		CashUSD:   dec("300"),
		FXRateCCL: dec("1762"),
	}
	got, err := NewPortfolio(raw)
	if err != nil {
		t.Fatalf("NewPortfolio(valid) error = %v; want nil", err)
	}
	if got.Positions[0].Symbol != "NVDA" || got.Positions[1].Symbol != "GGAL" {
		t.Errorf("NewPortfolio symbols = %q, %q; want NVDA, GGAL", got.Positions[0].Symbol, got.Positions[1].Symbol)
	}
	if !got.CashARS.IsZero() {
		t.Errorf("NewPortfolio cash_ars = %s; want 0 when omitted", got.CashARS)
	}
}
