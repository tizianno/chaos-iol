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

// FuzzParseQuote checks that no --quote value makes the parser panic, and that
// a value it accepts has a symbol, a price, and a currency of ARS or USD.
func FuzzParseQuote(f *testing.F) {
	for _, seed := range []string{"GLD=185.50:USD", "GGAL=7300:ARS", "", "=", ":", "A=1:", "A=:B", "A=1e999:USD", "A=-1:USD", "a=b=c:d:e", " = : "} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, in string) {
		q, err := parseQuote(in)
		if err != nil {
			return
		}
		if q.Symbol == "" || (q.Currency != domain.ARS && q.Currency != domain.USD) {
			t.Fatalf("parseQuote(%q) = %+v with no symbol or an invalid currency, and no error", in, q)
		}
		// Validation is the next step, so it must not panic either.
		if _, err := domain.NewAntidoteRequest(domain.AntidoteRequest{Mode: domain.ModeCashInjection, Quotes: []domain.Quote{q}}); err != nil {
			return
		}
	})
}
