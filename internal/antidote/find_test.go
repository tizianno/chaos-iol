package antidote

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/tizianno/chaos-iol/internal/domain"
)

func (w world) find(t *testing.T, mode domain.Mode, tau float64, symbols ...string) domain.AntidoteResult {
	t.Helper()
	w.opt.universe = universe(symbols...)
	got, err := w.opt.Find(context.Background(), w.p, domain.AntidoteRequest{BaseCurrency: domain.USD, Mode: mode, TargetMaxDrawdown: tau})
	if err != nil {
		t.Fatalf("Find() error = %v; want nil", err)
	}
	return got
}

// NVDA is out (it loses through the dominant factor), GLD works, and PESO
// would fix the crash and break the other scenario, so the guard stops it.
func TestFind_Injection(t *testing.T) {
	t.Parallel()

	got := newWorld(t).find(t, domain.ModeCashInjection, -0.08, "NVDA", "GLD", "PESO")
	if got.Status != domain.StatusProposals || len(got.Proposals) != 1 || got.Proposals[0].Antidote != "GLD" {
		t.Fatalf("Find() = %s %+v; want PROPOSALS with only GLD", got.Status, got.Proposals)
	}
	if got.SchemaVersion != domain.SchemaVersion || got.Reason != "" {
		t.Errorf("Find() schema %q, reason %q; want the schema version and no reason", got.SchemaVersion, got.Reason)
	}
}

// Both sources work for GLD. The swap that reaches tau comes before the one
// that is only partial, even though the partial one is funded with cash.
func TestFind_SwapRanksAHedgeThatReachesTauFirst(t *testing.T) {
	t.Parallel()

	got := newWorld(t).find(t, domain.ModeZeroCashSwap, -0.08, "GLD")
	if got.Status != domain.StatusProposals || len(got.Proposals) != 2 {
		t.Fatalf("Find() = %s with %d proposals; want PROPOSALS with 2", got.Status, len(got.Proposals))
	}
	if first, second := got.Proposals[0], got.Proposals[1]; first.SourceSymbol != "NVDA" || first.Partial || second.SourceSymbol != domain.SymbolCashUSD || !second.Partial {
		t.Errorf("Find() order = %s partial %v, then %s partial %v; want NVDA complete, then CASH_USD partial",
			first.SourceSymbol, first.Partial, second.SourceSymbol, second.Partial)
	}
}

// Every proposal must improve the worst scenario, and no proposal may leave a
// scenario below the worst drawdown the portfolio had before.
func TestFind_ProposalsKeepTheirPromises(t *testing.T) {
	t.Parallel()

	for _, mode := range []domain.Mode{domain.ModeCashInjection, domain.ModeZeroCashSwap} {
		got := newWorld(t).find(t, mode, -0.08, "GLD", "PESO")
		for _, pr := range got.Proposals {
			var before, lowest float64
			lowest = 1
			for _, row := range pr.Matrix {
				if row.ScenarioID == pr.TargetScenarioID {
					before = row.DrawdownBefore
					if !(row.DrawdownAfter > row.DrawdownBefore) {
						t.Errorf("%s %s: the worst scenario goes from %v to %v; want an improvement", mode, pr.Antidote, row.DrawdownBefore, row.DrawdownAfter)
					}
				}
				lowest = min(lowest, row.DrawdownAfter)
			}
			if lowest < before {
				t.Errorf("%s %s: a scenario ends at %v, below the old worst %v", mode, pr.Antidote, lowest, before)
			}
		}
	}
}

func TestFind_NoHedgeNeeded(t *testing.T) {
	t.Parallel()

	got := newWorld(t).find(t, domain.ModeCashInjection, -0.20, "GLD")
	if got.Status != domain.StatusNoHedgeNeeded || got.Proposals == nil || len(got.Proposals) != 0 || got.Reason == "" {
		t.Errorf("Find(tau -0.20) = %s, %v, %q; want NO_HEDGE_NEEDED, an empty non-nil list, and a reason", got.Status, got.Proposals, got.Reason)
	}
}

func TestFind_NoViableAntidote(t *testing.T) {
	t.Parallel()

	got := newWorld(t).find(t, domain.ModeCashInjection, -0.08, "PESO")
	if got.Status != domain.StatusNoViableAntidote || got.Proposals == nil || len(got.Proposals) != 0 {
		t.Fatalf("Find(PESO) = %s, %v; want NO_VIABLE_ANTIDOTE and an empty non-nil list", got.Status, got.Proposals)
	}
	if !strings.Contains(got.Reason, "would hurt another scenario") {
		t.Errorf("Find(PESO) reason = %q; want it to say what the guard stopped", got.Reason)
	}
	none := newWorld(t).find(t, domain.ModeCashInjection, -0.08, "NVDA")
	if none.Status != domain.StatusNoViableAntidote || !strings.Contains(none.Reason, "no antidote in the curated list") {
		t.Errorf("Find(NVDA only) = %s, %q; want NO_VIABLE_ANTIDOTE because no antidote is eligible", none.Status, none.Reason)
	}
}

// A cancelled search returns an error and nothing that looks like an answer.
func TestFind_CancelledReturnsNoResult(t *testing.T) {
	t.Parallel()

	w := newWorld(t)
	w.opt.universe = universe("GLD")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	got, err := w.opt.Find(ctx, w.p, domain.AntidoteRequest{BaseCurrency: domain.USD, Mode: domain.ModeCashInjection, TargetMaxDrawdown: -0.08})
	if !errors.Is(err, domain.ErrTimeout) || got.Status != "" || len(got.Proposals) != 0 {
		t.Errorf("Find(cancelled) = %+v, %v; want ErrTimeout and an empty result", got, err)
	}
}

// The same request gives the same bytes, run after run and with any number of
// workers.
func TestFind_Deterministic(t *testing.T) {
	t.Parallel()

	render := func(workers int, mode domain.Mode) string {
		w := newWorld(t)
		w.opt.workers = workers
		b, err := json.Marshal(w.find(t, mode, -0.08, "GLD", "PESO", "NVDA"))
		if err != nil {
			t.Fatalf("json.Marshal() error = %v; want nil", err)
		}
		return string(b)
	}
	for _, mode := range []domain.Mode{domain.ModeCashInjection, domain.ModeZeroCashSwap} {
		one, again, many := render(1, mode), render(1, mode), render(8, mode)
		if one != again || one != many {
			t.Errorf("Find(%s) differs between runs or worker counts:\n1: %s\n1: %s\n8: %s", mode, one, again, many)
		}
	}
}
