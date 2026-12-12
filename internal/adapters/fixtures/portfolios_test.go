package fixtures

import (
	"testing"

	"github.com/tizianno/chaos-iol/internal/domain"
)

func TestFixtures(t *testing.T) {
	names := Names()
	if len(names) < 3 {
		t.Fatalf("expected at least 3 fixtures, got %d", len(names))
	}

	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			raw, ok := Get(name)
			if !ok {
				t.Fatalf("Get(%q) returned ok=false", name)
			}

			portfolio, err := domain.NewPortfolio(raw)
			if err != nil {
				t.Fatalf("domain.NewPortfolio failed for fixture %q: %v", name, err)
			}

			if len(portfolio.Positions) == 0 && portfolio.CashARS.IsZero() && portfolio.CashUSD.IsZero() {
				t.Errorf("fixture %q has no positions and no cash", name)
			}

			if !portfolio.FXRateCCL.IsPositive() {
				t.Errorf("fixture %q has non-positive FXRateCCL: %v", name, portfolio.FXRateCCL)
			}
		})
	}

	// Test non-existent fixture
	_, ok := Get("non-existent-fixture")
	if ok {
		t.Error("Get(\"non-existent-fixture\") returned ok=true; want false")
	}
}
