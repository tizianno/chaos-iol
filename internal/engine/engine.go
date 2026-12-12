// Package engine runs the stress scenarios and computes the SPOF diagnosis.
// It performs no I/O.
package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"runtime"
	"time"

	"github.com/tizianno/chaos-iol/internal/domain"
)

// Math thresholds. Returns and ratios are fractions.
const (
	ClampMin          = -0.95
	ClampMax          = 3.0
	FalseDivTickerMax = 0.30
	FalseDivFactorMin = 0.55
	FalseDivMinAssets = 4
	// FalseDivMinCollapsing is how many tickers must depend on the dominant
	// factor before the alert fires. Without it, a portfolio whose factor
	// concentration comes from peso cash would be told its tickers collapse.
	FalseDivMinCollapsing = 2
	// UnmeasuredShareMax is the share of the invested value (cash excluded)
	// that can sit in assets with no profile before results get a warning. It
	// is a fraction: 0.20 means 20%. One in five dollars of the portfolio
	// with no measured risk is enough to qualify every number.
	UnmeasuredShareMax = 0.20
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

// DefaultTimeout bounds one run when the caller sets no timeout.
const DefaultTimeout = 5 * time.Second

// New builds an engine. A timeout or worker count of zero or less means the
// default: DefaultTimeout and one worker per CPU.
func New(scenarios []domain.Scenario, resolver ProfileResolver, timeout time.Duration, workers int, logger *slog.Logger) *Engine {
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	if workers <= 0 {
		workers = runtime.GOMAXPROCS(0)
	}
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	return &Engine{scenarios: scenarios, resolver: resolver, timeout: timeout, workers: workers, logger: logger}
}

// Timeout is the time limit the engine puts on one run. The optimizer uses
// the same limit for a whole hedge search.
func (e *Engine) Timeout() time.Duration { return e.timeout }

// Run stress-tests a validated portfolio. A timeout or cancellation returns
// domain.ErrTimeout and no partial result. An unknown scenario ID returns
// domain.ErrUnknownScenario.
//
// The deadline is checked before each scenario starts and once more when they
// are all done. A scenario already running is not interrupted, which is fine
// because each one takes microseconds. If the deadline passes while the last
// scenario runs, the result is dropped and ErrTimeout is returned even though
// it was complete: a late answer is never passed off as an on-time one.
func (e *Engine) Run(ctx context.Context, p domain.Portfolio, req domain.AttackRequest) (domain.AttackResult, error) {
	scenarios, err := selectScenarios(e.scenarios, req.ScenarioIDs)
	if err != nil {
		return domain.AttackResult{}, err
	}
	if len(scenarios) == 0 {
		return domain.AttackResult{}, errors.New("no scenarios to run")
	}
	b, err := newBook(p, e.resolver)
	if err != nil {
		return domain.AttackResult{}, err
	}

	ctx, cancel := context.WithTimeout(ctx, e.timeout)
	defer cancel()
	outcomes := make([]outcome, len(scenarios))
	runErr := RunIndexed(ctx, e.logger, len(scenarios), e.workers, func(i int) error {
		o, scenarioErr := b.runScenario(scenarios[i])
		outcomes[i] = o
		return scenarioErr
	})
	if ctx.Err() != nil {
		return domain.AttackResult{}, fmt.Errorf("%w: %w", domain.ErrTimeout, ctx.Err())
	}
	if runErr != nil {
		return domain.AttackResult{}, runErr
	}

	rankOutcomes(outcomes, req.BaseCurrency)
	return assemble(b, outcomes, req.BaseCurrency), nil
}
