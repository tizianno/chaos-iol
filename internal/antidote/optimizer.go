// Package antidote searches for the smallest hedge that improves the worst
// scenario and filters it through the Side-Effect Guard. It performs no I/O.
package antidote

import (
	"context"
	"errors"
	"log/slog"

	"github.com/tizianno/chaos-iol/internal/domain"
	"github.com/tizianno/chaos-iol/internal/engine"
)

// Optimizer constants. Fractions, not percentages.
const (
	SwapStep            = 0.01
	SwapMaxFraction     = 0.50
	SwapMaxFractionCash = 1.00
	GuardTolerance      = 0.005
	DominantBetaMax     = 0.30
	DefaultTau          = -0.08
)

// Optimizer proposes hedges. It never places orders.
type Optimizer struct {
	engine   *engine.Engine
	resolver engine.ProfileResolver
	universe []domain.AntidoteDef
	logger   *slog.Logger
}

// New builds an optimizer over the curated antidote universe.
func New(e *engine.Engine, resolver engine.ProfileResolver, universe []domain.AntidoteDef, logger *slog.Logger) *Optimizer {
	return &Optimizer{engine: e, resolver: resolver, universe: universe, logger: logger}
}

// Find returns up to 3 hedge proposals, NO_HEDGE_NEEDED, or NO_VIABLE_ANTIDOTE.
func (o *Optimizer) Find(ctx context.Context, p domain.Portfolio, req domain.AntidoteRequest) (domain.AntidoteResult, error) {
	return domain.AntidoteResult{}, errors.New("not implemented")
}
