package domain

import (
	"errors"
	"math"
	"testing"

	"github.com/shopspring/decimal"
)

func wantFieldError(t *testing.T, name string, err error) {
	t.Helper()
	var fe *FieldError
	if !errors.As(err, &fe) {
		t.Errorf("%s error = %v; want *FieldError", name, err)
	}
}

func TestNewAttackRequest(t *testing.T) {
	t.Parallel()

	got, err := NewAttackRequest(AttackRequest{})
	if err != nil || got.BaseCurrency != USD {
		t.Errorf("NewAttackRequest({}) = %+v, %v; want base currency USD and no error", got, err)
	}
	_, err = NewAttackRequest(AttackRequest{BaseCurrency: ARS})
	wantFieldError(t, "base_currency ARS", err)
	_, err = NewAttackRequest(AttackRequest{ScenarioIDs: []string{"fx_jump_25", "fx_jump_25"}})
	wantFieldError(t, "duplicate scenario id", err)
	_, err = NewAttackRequest(AttackRequest{ScenarioIDs: make([]string, MaxScenarios+1)})
	if !errors.Is(err, ErrLimitExceeded) {
		t.Errorf("NewAttackRequest with %d ids error = %v; want ErrLimitExceeded", MaxScenarios+1, err)
	}
}

func TestNewAntidoteRequest_Rejects(t *testing.T) {
	t.Parallel()

	negative := dec("-1")
	tests := []struct {
		name string
		req  AntidoteRequest
	}{
		{"missing mode", AntidoteRequest{}},
		{"unknown mode", AntidoteRequest{Mode: "SELL_EVERYTHING"}},
		{"drawdown as a percent", AntidoteRequest{Mode: ModeCashInjection, TargetMaxDrawdown: -8}},
		{"drawdown of zero loss or more", AntidoteRequest{Mode: ModeCashInjection, TargetMaxDrawdown: 0.05}},
		{"drawdown NaN", AntidoteRequest{Mode: ModeCashInjection, TargetMaxDrawdown: math.NaN()}},
		{"negative budget", AntidoteRequest{Mode: ModeCashInjection, MaxBudgetUSD: &negative}},
		{"quote with zero price", AntidoteRequest{Mode: ModeCashInjection, Quotes: []Quote{{Symbol: "GLD", Price: decimal.Zero, Currency: ARS}}}},
		{"quote with bad currency", AntidoteRequest{Mode: ModeCashInjection, Quotes: []Quote{{Symbol: "GLD", Price: dec("10"), Currency: "EUR"}}}},
		{"duplicate quote after normalization", AntidoteRequest{Mode: ModeCashInjection, Quotes: []Quote{
			{Symbol: "GLD", Price: dec("10"), Currency: ARS}, {Symbol: "gld-ci", Price: dec("11"), Currency: ARS}}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := NewAntidoteRequest(tt.req)
			wantFieldError(t, tt.name, err)
		})
	}
	_, err := NewAntidoteRequest(AntidoteRequest{Mode: ModeCashInjection, Quotes: make([]Quote, MaxQuotes+1)})
	if !errors.Is(err, ErrLimitExceeded) {
		t.Errorf("NewAntidoteRequest with %d quotes error = %v; want ErrLimitExceeded", MaxQuotes+1, err)
	}
}

// An omitted budget means no cap, and a budget of zero means nothing to spend.
// Mixing them up would allow unlimited spending.
func TestNewAntidoteRequest_Defaults(t *testing.T) {
	t.Parallel()

	got, err := NewAntidoteRequest(AntidoteRequest{Mode: ModeZeroCashSwap})
	if err != nil {
		t.Fatalf("NewAntidoteRequest(defaults) error = %v; want nil", err)
	}
	if got.TargetMaxDrawdown != DefaultTargetMaxDrawdown || got.BaseCurrency != USD || got.MaxBudgetUSD != nil {
		t.Errorf("NewAntidoteRequest(defaults) = %+v; want tau -0.08, USD, and no budget cap", got)
	}
	zero := decimal.Zero
	got, err = NewAntidoteRequest(AntidoteRequest{Mode: ModeZeroCashSwap, MaxBudgetUSD: &zero})
	if err != nil || got.MaxBudgetUSD == nil || !got.MaxBudgetUSD.IsZero() {
		t.Errorf("NewAntidoteRequest(budget 0) = %+v, %v; want a zero budget kept", got, err)
	}
}
