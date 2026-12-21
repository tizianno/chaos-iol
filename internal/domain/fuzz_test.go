package domain

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/shopspring/decimal"
)

// isTypedInputError reports whether err is one of the errors the trust
// boundary is allowed to return for bad input.
func isTypedInputError(err error) bool {
	var fieldErr *FieldError
	return errors.As(err, &fieldErr) ||
		errors.Is(err, ErrEmptyPortfolio) ||
		errors.Is(err, ErrInvalidFX) ||
		errors.Is(err, ErrLimitExceeded)
}

// isCleanSymbol reports whether s holds only what a report or a log can carry
// safely: ASCII letters, digits, '.', '-' and '_', and at most MaxSymbolLength.
func isCleanSymbol(s string) bool {
	if s == "" || len(s) > MaxSymbolLength {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		letter := c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
		digit := c >= '0' && c <= '9'
		if !letter && !digit && c != '.' && c != '-' && c != '_' {
			return false
		}
	}
	return true
}

// hasOnlySymbolCharacters reports whether every byte of s is an ASCII letter,
// a digit, '.', '-' or '_'.
func hasOnlySymbolCharacters(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		letter := c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
		digit := c >= '0' && c <= '9'
		if !letter && !digit && c != '.' && c != '-' && c != '_' {
			return false
		}
	}
	return true
}

// boundedDecimal reports whether d is inside the decimal limits.
func boundedDecimal(d decimal.Decimal) bool { return CheckDecimal("fuzz", d) == nil }

// Bug it catches: a symbol that passes the check but carries markup, spaces, or
// a non-ASCII letter that upper-casing turns into an ASCII one (the long s).
func FuzzNormalizeSymbol(f *testing.F) {
	for _, s := range []string{"NVDA", " ggal.ba ", "AL30D-24H", "AL30-CI-24H", "", "-CI", "ſ", "<script>", "A\x00B", "A B", strings.Repeat("A", 100)} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		normalized := NormalizeSymbol(s)
		if err := checkSymbol("symbol", s, normalized); err != nil {
			return
		}
		if !isCleanSymbol(normalized) {
			t.Errorf("checkSymbol accepted %q (normalized %q); want only letters, digits, '.', '-', '_' and at most %d characters", s, normalized, MaxSymbolLength)
		}
		// The text the user sent must be clean too: upper-casing turns a long s
		// into an S, which would hide a different ticker behind a valid one.
		if trimmed := strings.TrimSpace(s); !hasOnlySymbolCharacters(trimmed) {
			t.Errorf("checkSymbol accepted %q, which has a character outside letters, digits, '.', '-', '_'", s)
		}
	})
}

// Bug it catches: a portfolio that panics the decoder or the validator, or one
// that is accepted although it breaks a rule the math relies on.
func FuzzNewPortfolio(f *testing.F) {
	for _, s := range []string{
		`{"positions":[{"symbol":"NVDA","quantity":"10","market_value":"2000.00","currency":"USD"}],"cash_usd":"500","fx_rate_ccl":"1762.00"}`,
		`{"positions":[],"cash_ars":"0","cash_usd":"0","fx_rate_ccl":"1762"}`,
		`{"positions":[{"symbol":"X","quantity":"1e9000","market_value":"1","currency":"USD"}],"fx_rate_ccl":"1"}`,
		`{"fx_rate_ccl":"1e-9000","cash_usd":"1"}`,
		`{"positions":[{"symbol":"A","quantity":"-1","market_value":"0","currency":"EUR"}],"fx_rate_ccl":"0"}`,
		`{"positions":[{"symbol":"ſ","quantity":"1","market_value":"1","currency":"USD"}],"fx_rate_ccl":"1"}`,
		`{"positions":[{"symbol":"A","quantity":"1","market_value":"1","currency":"USD"},{"symbol":"a-ci","quantity":"1","market_value":"1","currency":"USD"}],"fx_rate_ccl":"1"}`,
		`{"positions":[{"symbol":"CASH_USD","quantity":"1","market_value":"1","currency":"USD"}],"fx_rate_ccl":"1"}`,
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		var raw RawPortfolio
		if err := json.Unmarshal(data, &raw); err != nil {
			return
		}
		p, err := NewPortfolio(raw)
		if err != nil {
			if !isTypedInputError(err) {
				t.Errorf("NewPortfolio(%q) error = %v; want a typed input error", data, err)
			}
			return
		}
		if len(p.Positions) > MaxPositions {
			t.Errorf("NewPortfolio(%q) accepted %d positions; want at most %d", data, len(p.Positions), MaxPositions)
		}
		if len(p.Positions) == 0 && p.CashARS.IsZero() && p.CashUSD.IsZero() {
			t.Errorf("NewPortfolio(%q) accepted an empty portfolio", data)
		}
		if !p.FXRateCCL.IsPositive() || !boundedDecimal(p.FXRateCCL) {
			t.Errorf("NewPortfolio(%q) accepted fx_rate_ccl %s; want a positive, bounded rate", data, p.FXRateCCL)
		}
		for name, cash := range map[string]decimal.Decimal{"cash_ars": p.CashARS, "cash_usd": p.CashUSD} {
			if cash.IsNegative() || !boundedDecimal(cash) {
				t.Errorf("NewPortfolio(%q) accepted %s %s; want a non-negative, bounded amount", data, name, cash)
			}
		}
		seen := make(map[string]struct{}, len(p.Positions))
		for _, pos := range p.Positions {
			if !isCleanSymbol(pos.Symbol) || pos.Symbol == SymbolCashARS || pos.Symbol == SymbolCashUSD {
				t.Errorf("NewPortfolio(%q) accepted symbol %q", data, pos.Symbol)
			}
			if _, dup := seen[pos.Symbol]; dup {
				t.Errorf("NewPortfolio(%q) accepted symbol %q twice", data, pos.Symbol)
			}
			seen[pos.Symbol] = struct{}{}
			if pos.Currency != ARS && pos.Currency != USD {
				t.Errorf("NewPortfolio(%q) accepted currency %q", data, pos.Currency)
			}
			if !pos.Quantity.IsPositive() || !boundedDecimal(pos.Quantity) || !pos.MarketValue.IsPositive() || !boundedDecimal(pos.MarketValue) {
				t.Errorf("NewPortfolio(%q) accepted quantity %s and market_value %s; want positive, bounded amounts", data, pos.Quantity, pos.MarketValue)
			}
		}
	})
}

// Bug it catches: a hedge request that panics the validator, or one accepted
// with a target, a budget, or a quote the sizing math cannot trust.
func FuzzNewAntidoteRequest(f *testing.F) {
	for _, s := range []string{
		`{"mode":"CASH_INJECTION"}`,
		`{"mode":"ZERO_CASH_SWAP","target_max_drawdown":-0.1,"max_budget_usd":"0","quotes":[{"symbol":"GLD","price":"200","currency":"USD"}]}`,
		`{"mode":"CASH_INJECTION","target_max_drawdown":-2}`,
		`{"mode":"CASH_INJECTION","max_budget_usd":"1e9000"}`,
		`{"mode":"CASH_INJECTION","max_budget_usd":"-1"}`,
		`{"mode":"NOPE"}`,
		`{"mode":"CASH_INJECTION","base_currency":"ARS"}`,
		`{"mode":"CASH_INJECTION","quotes":[{"symbol":"GLD","price":"0","currency":"USD"}]}`,
		`{"mode":"CASH_INJECTION","quotes":[{"symbol":"GLD","price":"1","currency":"USD"},{"symbol":"gld-ci","price":"1","currency":"USD"}]}`,
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		var req AntidoteRequest
		if err := json.Unmarshal(data, &req); err != nil {
			return
		}
		got, err := NewAntidoteRequest(req)
		if err != nil {
			if !isTypedInputError(err) {
				t.Errorf("NewAntidoteRequest(%q) error = %v; want a typed input error", data, err)
			}
			return
		}
		if got.Mode != ModeCashInjection && got.Mode != ModeZeroCashSwap {
			t.Errorf("NewAntidoteRequest(%q) accepted mode %q", data, got.Mode)
		}
		if got.BaseCurrency != USD {
			t.Errorf("NewAntidoteRequest(%q) base currency = %q; want USD", data, got.BaseCurrency)
		}
		if !(got.TargetMaxDrawdown > -1 && got.TargetMaxDrawdown < 0) {
			t.Errorf("NewAntidoteRequest(%q) target = %v; want a fraction in (-1, 0)", data, got.TargetMaxDrawdown)
		}
		if got.MaxBudgetUSD != nil && (got.MaxBudgetUSD.IsNegative() || !boundedDecimal(*got.MaxBudgetUSD)) {
			t.Errorf("NewAntidoteRequest(%q) accepted budget %s; want a non-negative, bounded amount", data, got.MaxBudgetUSD)
		}
		if len(got.Quotes) > MaxQuotes {
			t.Errorf("NewAntidoteRequest(%q) accepted %d quotes; want at most %d", data, len(got.Quotes), MaxQuotes)
		}
		seen := make(map[string]struct{}, len(got.Quotes))
		for _, q := range got.Quotes {
			if !isCleanSymbol(q.Symbol) {
				t.Errorf("NewAntidoteRequest(%q) accepted quote symbol %q", data, q.Symbol)
			}
			if _, dup := seen[q.Symbol]; dup {
				t.Errorf("NewAntidoteRequest(%q) accepted quote symbol %q twice", data, q.Symbol)
			}
			seen[q.Symbol] = struct{}{}
			if !q.Price.IsPositive() || !boundedDecimal(q.Price) || (q.Currency != ARS && q.Currency != USD) {
				t.Errorf("NewAntidoteRequest(%q) accepted quote %q at %s %s", data, q.Symbol, q.Price, q.Currency)
			}
		}
	})
}
