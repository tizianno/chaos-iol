// Package antidote searches for the smallest hedge that improves the worst
// scenario and filters it through the Side-Effect Guard. It performs no I/O.
package antidote

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"runtime"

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
)

// Optimizer proposes hedges. It never places orders.
type Optimizer struct {
	engine   *engine.Engine
	resolver engine.ProfileResolver
	universe []domain.AntidoteDef
	logger   *slog.Logger
	workers  int
}

// New builds an optimizer over the curated antidote universe. A nil logger
// discards its output.
func New(e *engine.Engine, resolver engine.ProfileResolver, universe []domain.AntidoteDef, logger *slog.Logger) *Optimizer {
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	return &Optimizer{engine: e, resolver: resolver, universe: universe, logger: logger, workers: runtime.GOMAXPROCS(0)}
}

// Find returns up to 3 hedge proposals, NO_HEDGE_NEEDED, or NO_VIABLE_ANTIDOTE.
// The last two are results and not errors. It trusts a request that already
// went through domain.NewAntidoteRequest.
//
// The search runs one worker per candidate, at most o.workers at a time. Each
// worker runs every scenario one after the other and writes only to its own
// slot, so the order they finish in changes nothing. A timeout or a
// cancellation returns domain.ErrTimeout and no proposals.
func (o *Optimizer) Find(ctx context.Context, p domain.Portfolio, req domain.AntidoteRequest) (domain.AntidoteResult, error) {
	ctx, cancel := context.WithTimeout(ctx, o.engine.Timeout())
	defer cancel()

	before, err := o.engine.Evaluate(p, nil)
	if err != nil {
		return domain.AntidoteResult{}, err
	}
	worst := before.Worst()
	scenario := o.engine.Scenarios()[worst]
	tau := req.TargetMaxDrawdown

	if before.Scenarios[worst].DrawdownUSD >= tau {
		reason := "the worst situation we tested already stays within your loss target"
		// A portfolio of unknown assets always looks fine, so say so here.
		if share := engine.UnmeasuredShare(before.Lines); share > engine.UnmeasuredShareMax {
			reason += ". Warning: " + engine.UnmeasuredNotice(share)
		}
		return result(domain.StatusNoHedgeNeeded, nil, reason), nil
	}

	dominant := before.Scenarios[worst].DominantLoss
	candidates := eligibleCandidates(o.universe, o.resolver, scenario, dominant, dominant != "")
	if len(candidates) == 0 {
		return result(domain.StatusNoViableAntidote, nil,
			"no antidote in the curated list is known, liquid enough, and free of the risk factor that drives the loss"), nil
	}

	found := make([][]hedge, len(candidates))
	tallies := make([]tally, len(candidates))
	runErr := engine.RunIndexed(ctx, o.logger, len(candidates), o.workers, func(i int) error {
		hs, t, searchErr := o.hedgesFor(p, req, before, worst, scenario, candidates[i])
		found[i], tallies[i] = hs, t
		return searchErr
	})
	if ctx.Err() != nil {
		return domain.AntidoteResult{}, fmt.Errorf("%w: %w", domain.ErrTimeout, ctx.Err())
	}
	if runErr != nil {
		return domain.AntidoteResult{}, runErr
	}

	// Merge in candidate order, so nothing depends on which worker was first.
	var all []hedge
	var total tally
	for i := range candidates {
		all = append(all, found[i]...)
		total.add(tallies[i])
	}
	ranked := rankHedges(all)
	if len(ranked) == 0 {
		return result(domain.StatusNoViableAntidote, nil, noViableReason(total)), nil
	}
	proposals := make([]domain.Proposal, len(ranked))
	for i, h := range ranked {
		proposals[i] = h.proposal
	}
	return result(domain.StatusProposals, proposals, ""), nil
}

// result builds an AntidoteResult whose proposals are never nil, so they
// serialize as [] and not null.
func result(status domain.Status, proposals []domain.Proposal, reason string) domain.AntidoteResult {
	if proposals == nil {
		proposals = make([]domain.Proposal, 0)
	}
	return domain.AntidoteResult{SchemaVersion: domain.SchemaVersion, Status: status, Proposals: proposals, Reason: reason}
}
