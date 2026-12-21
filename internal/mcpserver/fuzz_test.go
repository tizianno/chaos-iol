package mcpserver

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/tizianno/chaos-iol/internal/domain"
)

// Bug it catches: tool arguments that panic or hang the decoder, such as a
// decimal like "1e9000", or arguments that decode and then slip an invalid
// portfolio or request past the validators.
func FuzzDecodeArguments(f *testing.F) {
	for _, s := range []string{
		`{"positions":[{"symbol":"NVDA","quantity":"10","market_value":"2000.00","currency":"USD"}],"cash_usd":"500","fx_rate_ccl":"1762.00"}`,
		`{"positions":[],"fx_rate_ccl":"1","mode":"CASH_INJECTION","max_budget_usd":null}`,
		`{"positions":[{"symbol":"X","quantity":"1e9000","market_value":"1","currency":"USD"}],"fx_rate_ccl":"1"}`,
		`{"fx_rate_ccl":"1","unknown_field":1}`,
		`{"fx_rate_ccl":"1"} {"second":"document"}`,
		`{"mode":"ZERO_CASH_SWAP","quotes":[{"symbol":"GLD","price":"1e-9000","currency":"USD"}],"fx_rate_ccl":"1","cash_usd":"1"}`,
		`[]`, `null`, `""`, `{`, ``,
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		var attack attackInput
		if err := decodeArguments(json.RawMessage(data), &attack); err == nil {
			checkPortfolioBoundary(t, data, attack.raw())
		}
		var hedge antidoteInput
		if err := decodeArguments(json.RawMessage(data), &hedge); err == nil {
			checkPortfolioBoundary(t, data, hedge.raw())
			req := domain.AntidoteRequest{
				BaseCurrency:      hedge.BaseCurrency,
				Mode:              hedge.Mode,
				TargetMaxDrawdown: hedge.TargetMaxDrawdown,
				MaxBudgetUSD:      hedge.MaxBudgetUSD,
				Quotes:            hedge.Quotes,
			}
			if _, err := domain.NewAntidoteRequest(req); err != nil && !isTypedDomainError(err) {
				t.Errorf("NewAntidoteRequest(%q) error = %v; want a typed input error", data, err)
			}
		}
	})
}

// checkPortfolioBoundary validates a decoded portfolio and requires a typed
// error when it is rejected.
func checkPortfolioBoundary(t *testing.T, data []byte, raw domain.RawPortfolio) {
	t.Helper()
	if _, err := domain.NewPortfolio(raw); err != nil && !isTypedDomainError(err) {
		t.Errorf("NewPortfolio(%q) error = %v; want a typed input error", data, err)
	}
}

// isTypedDomainError reports whether err is one of the errors the validators
// are allowed to return for bad input.
func isTypedDomainError(err error) bool {
	var fieldErr *domain.FieldError
	return errors.As(err, &fieldErr) ||
		errors.Is(err, domain.ErrEmptyPortfolio) ||
		errors.Is(err, domain.ErrInvalidFX) ||
		errors.Is(err, domain.ErrLimitExceeded)
}
