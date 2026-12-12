package antidote

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
)

// maxProposals is the most proposals a result returns.
const maxProposals = 3

// rankHedges orders the hedges that passed the guard and keeps the best three.
// The order is total, so the result never depends on the order the hedges were
// found in, or on how many workers found them:
//
//  1. a hedge that reaches tau before a partial one
//  2. funded by idle cash before selling a position
//  3. less new capital
//  4. a bigger improvement in the worst scenario
//  5. a bigger drop in the factor concentration (HHI_factor)
//  6. antidote symbol, ascending
//  7. source symbol, ascending
func rankHedges(hs []hedge) []hedge {
	out := slices.Clone(hs)
	slices.SortStableFunc(out, func(a, b hedge) int {
		if c := cmp.Compare(boolRank(!a.reachesTau), boolRank(!b.reachesTau)); c != 0 {
			return c
		}
		if c := cmp.Compare(boolRank(!a.fromCash), boolRank(!b.fromCash)); c != 0 {
			return c
		}
		if c := a.capitalUSD.Cmp(b.capitalUSD); c != 0 {
			return c
		}
		if c := cmp.Compare(b.improvement, a.improvement); c != 0 {
			return c
		}
		if c := cmp.Compare(b.hhiGain, a.hhiGain); c != 0 {
			return c
		}
		if c := cmp.Compare(a.proposal.Antidote, b.proposal.Antidote); c != 0 {
			return c
		}
		return cmp.Compare(a.proposal.SourceSymbol, b.proposal.SourceSymbol)
	})
	return out[:min(len(out), maxProposals)]
}

// boolRank sorts false before true.
func boolRank(b bool) int {
	if b {
		return 1
	}
	return 0
}

// noViableReason explains an empty result. It says what was turned down and
// why, so the reader can tell a budget problem from a risk problem.
func noViableReason(t tally) string {
	var why []string
	if t.hurtsAnother > 0 {
		why = append(why, fmt.Sprintf("%d would hurt another scenario beyond its floor", t.hurtsAnother))
	}
	if t.noImprovement > 0 {
		why = append(why, fmt.Sprintf("%d would not improve the worst scenario", t.noImprovement))
	}
	if t.cannotReachTau > 0 {
		why = append(why, fmt.Sprintf("%d do not return more than the target in the worst scenario", t.cannotReachTau))
	}
	if t.noWholeUnit > 0 {
		why = append(why, fmt.Sprintf("%d are too small for one whole unit at the quoted prices", t.noWholeUnit))
	}
	if t.nothingToSpend > 0 {
		why = append(why, "the budget leaves nothing to spend")
	}
	if len(why) == 0 {
		return "no hedge could be built"
	}
	return "no hedge is viable: " + strings.Join(why, "; ")
}
