package domain

import (
	"errors"
	"fmt"
)

// ErrEmptyPortfolio is returned when a portfolio has no positions and no cash.
var ErrEmptyPortfolio = errors.New("portfolio is empty")

// ErrInvalidFX is returned when fx_rate_ccl is not strictly positive.
var ErrInvalidFX = errors.New("fx_rate_ccl must be greater than zero")

// ErrUnknownScenario is returned when a scenario ID is not in the catalog.
var ErrUnknownScenario = errors.New("unknown scenario id")

// ErrLimitExceeded is returned when a request exceeds a count limit.
var ErrLimitExceeded = errors.New("request limit exceeded")

// ErrTimeout is returned when a run is cancelled or times out. It wraps the
// context error.
var ErrTimeout = errors.New("run timed out or was cancelled")

// ErrNonFinite is returned when a computed float is NaN or infinite, so it
// never reaches an output.
var ErrNonFinite = errors.New("result is not a finite number")

// FieldError describes one invalid input field. MCP maps it to invalid_input.
type FieldError struct {
	Field  string
	Value  string
	Reason string
}

// Error implements error.
func (e *FieldError) Error() string {
	return fmt.Sprintf("invalid %s %q: %s", e.Field, e.Value, e.Reason)
}
