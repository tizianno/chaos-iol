package engine

import (
	"testing"

	"github.com/shopspring/decimal"

	"github.com/tizianno/chaos-iol/internal/domain"
)

// fakeResolver gives every symbol a catalog-resolved profile with no betas.
type fakeResolver struct{}

func (fakeResolver) Resolve(symbol string) domain.AssetProfile {
	return domain.AssetProfile{Symbol: symbol, Resolution: domain.ResolvedCatalog}
}

func dec(s string) decimal.Decimal { return decimal.RequireFromString(s) }

// Values are computed by hand with a CCL rate of 1250 ARS per USD.
func TestNewBook_Valuation(t *testing.T) {
	t.Parallel()

	p := domain.Portfolio{
		Positions: []domain.Position{
			{Symbol: "NVDA", Quantity: dec("120"), MarketValue: dec("2400000"), Currency: domain.ARS},
			{Symbol: "GLD", Quantity: dec("10"), MarketValue: dec("1000"), Currency: domain.USD},
		},
		CashARS:   dec("125000"),
		CashUSD:   dec("50"),
		FXRateCCL: dec("1250"),
	}
	b, err := newBook(p, fakeResolver{})
	if err != nil {
		t.Fatalf("newBook() error = %v; want nil", err)
	}

	want := []struct{ symbol, usd, ars string }{
		{"CASH_ARS", "100", "125000"},
		{"CASH_USD", "50", "62500"},
		{"GLD", "1000", "1250000"},
		{"NVDA", "1920", "2400000"},
	}
	if len(b.holdings) != len(want) {
		t.Fatalf("newBook() has %d holdings; want %d", len(b.holdings), len(want))
	}
	for i, w := range want {
		h := b.holdings[i]
		if h.symbol != w.symbol || !h.valueUSD.Equal(dec(w.usd)) || !h.valueARS.Equal(dec(w.ars)) {
			t.Errorf("holding %d = %s %s USD %s ARS; want %s %s USD %s ARS", i, h.symbol, h.valueUSD, h.valueARS, w.symbol, w.usd, w.ars)
		}
	}
	if !b.totalUSD.Equal(dec("3070")) || !b.totalARS.Equal(dec("3837500")) {
		t.Errorf("newBook() totals = %s USD %s ARS; want 3070 USD 3837500 ARS", b.totalUSD, b.totalARS)
	}
}

func TestNewBook_ZeroCashLinesAreSkipped(t *testing.T) {
	t.Parallel()

	p := domain.Portfolio{
		Positions: []domain.Position{{Symbol: "GLD", Quantity: dec("1"), MarketValue: dec("100"), Currency: domain.USD}},
		FXRateCCL: dec("1250"),
	}
	b, err := newBook(p, fakeResolver{})
	if err != nil {
		t.Fatalf("newBook() error = %v; want nil", err)
	}
	if len(b.holdings) != 1 {
		t.Errorf("newBook() has %d holdings; want 1 (no zero cash lines)", len(b.holdings))
	}
}
