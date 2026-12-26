package main

import (
	"os"
	"strings"
	"testing"

	"github.com/tizianno/chaos-iol/internal/domain"
)

// FuzzReadPortfolio checks that no input makes the portfolio reader or the
// validation behind it panic, and that an accepted input stays inside the cap.
// Run it for real with make fuzz.
func FuzzReadPortfolio(f *testing.F) {
	if example, err := os.ReadFile(examplePath); err == nil {
		f.Add(string(example))
	}
	f.Add(validPortfolio)
	f.Add(validPortfolio + " {}")
	f.Add(`{}`)
	f.Add(`[]`)
	f.Add(`{"positions":null,"fx_rate_ccl":"1e999"}`)
	f.Add(`{"positions":[{"symbol":"` + strings.Repeat("A", 64) + `","quantity":"1e-30","market_value":"1e30","currency":"X"}],"fx_rate_ccl":"-1"}`)
	f.Fuzz(func(t *testing.T, in string) {
		raw, err := readPortfolio(strings.NewReader(in))
		if err != nil {
			return
		}
		if len(in) > maxPortfolioBytes {
			t.Fatalf("readPortfolio accepted %d bytes; the cap is %d", len(in), maxPortfolioBytes)
		}
		// Validation is the next step of the command, so it must not panic either.
		if _, err := domain.NewPortfolio(raw); err != nil {
			return
		}
	})
}
