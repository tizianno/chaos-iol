package antidote

import (
	"testing"

	"github.com/tizianno/chaos-iol/internal/domain"
)

// At 1250 ARS per USD, 12500 ARS is 10 USD, and a quote in USD is left alone.
func TestQuotePriceUSD(t *testing.T) {
	t.Parallel()

	quotes := []domain.Quote{
		{Symbol: "GLD", Price: dec("12500"), Currency: domain.ARS},
		{Symbol: "SPY", Price: dec("42.5"), Currency: domain.USD},
	}
	if got, err := quotePriceUSD(quotes, "GLD", dec("1250")); err != nil || got == nil || !got.Equal(dec("10")) {
		t.Errorf("quotePriceUSD(GLD) = %v, %v; want 10", got, err)
	}
	if got, err := quotePriceUSD(quotes, "SPY", dec("1250")); err != nil || got == nil || !got.Equal(dec("42.5")) {
		t.Errorf("quotePriceUSD(SPY) = %v, %v; want 42.5", got, err)
	}
	if got, err := quotePriceUSD(quotes, "KO", dec("1250")); err != nil || got != nil {
		t.Errorf("quotePriceUSD(KO) = %v, %v; want nil: there is no quote", got, err)
	}
}

// 10 units worth 2,500,000 ARS at 1250 are 2000 USD, so 200 USD a unit.
func TestPositionUnitPriceUSD(t *testing.T) {
	t.Parallel()

	inPesos := domain.Position{Symbol: "NVDA", Quantity: dec("10"), MarketValue: dec("2500000"), Currency: domain.ARS}
	if got, err := positionUnitPriceUSD(inPesos, dec("1250")); err != nil || !got.Equal(dec("200")) {
		t.Errorf("positionUnitPriceUSD(pesos) = %v, %v; want 200", got, err)
	}
	inDollars := domain.Position{Symbol: "NVDA", Quantity: dec("8"), MarketValue: dec("1000"), Currency: domain.USD}
	if got, err := positionUnitPriceUSD(inDollars, dec("1250")); err != nil || !got.Equal(dec("125")) {
		t.Errorf("positionUnitPriceUSD(dollars) = %v, %v; want 125", got, err)
	}
}
