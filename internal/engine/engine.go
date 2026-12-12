// Package engine runs the stress scenarios and computes the SPOF diagnosis.
// It performs no I/O.
package engine

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/tizianno/chaos-iol/internal/domain"
)

// Math thresholds. Returns and ratios are fractions.
const (
	ClampMin          = -0.95
	ClampMax          = 3.0
	FalseDivTickerMax = 0.30
	FalseDivFactorMin = 0.55
	FalseDivMinAssets = 4
)

// ProfileResolver maps a normalized symbol to its asset profile.
type ProfileResolver interface {
	Resolve(symbol string) domain.AssetProfile
}

// Engine runs scenarios over a portfolio.
type Engine struct {
	scenarios []domain.Scenario
	resolver  ProfileResolver
	timeout   time.Duration
	workers   int
	logger    *slog.Logger
}

// workerGroup keeps the errgroup dependency until the real runner uses it.
type workerGroup = errgroup.Group

// New builds an engine. The timeout and worker count come from config.
func New(scenarios []domain.Scenario, resolver ProfileResolver, timeout time.Duration, workers int, logger *slog.Logger) *Engine {
	return &Engine{scenarios: scenarios, resolver: resolver, timeout: timeout, workers: workers, logger: logger}
}

// Run stress-tests a validated portfolio. A timeout returns domain.ErrTimeout
// and no partial result.
func (e *Engine) Run(ctx context.Context, p domain.Portfolio, req domain.AttackRequest) (domain.AttackResult, error) {
	return domain.AttackResult{}, errors.New("not implemented")
}
