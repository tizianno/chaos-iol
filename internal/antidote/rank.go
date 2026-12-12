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
// found in, or on how many workers found them. A hedge that reaches tau comes
// before a partial one. Then the two groups use different criteria:
//
//	reaches tau:   cash before position, less capital, bigger improvement, bigger HHI drop
//	partial:       bigger improvement, bigger HHI drop, cash before position, less capital
//
// Among hedges that reach tau, the funding source is the real choice, because
// all of them do the job. Among partial ones, none does, so the one that gets
// closest wins; otherwise a cash swap that barely moves the drawdown would be
// proposal #1. The last two keys are the antidote symbol and the source
// symbol, ascending.
func rankHedges(hs []hedge) []hedge {
	out := slices.Clone(hs)
	slices.SortStableFunc(out, func(a, b hedge) int {
		if c := cmp.Compare(boolRank(!a.reachesTau), boolRank(!b.reachesTau)); c != 0 {
			return c
		}
		if a.reachesTau {
			if c := compareFunding(a, b); c != 0 {
				return c
			}
			if c := compareGain(a, b); c != 0 {
				return c
			}
		} else {
			if c := compareGain(a, b); c != 0 {
				return c
			}
			if c := compareFunding(a, b); c != 0 {
				return c
			}
		}
		if c := cmp.Compare(a.proposal.Antidote, b.proposal.Antidote); c != 0 {
			return c
		}
		return cmp.Compare(a.proposal.SourceSymbol, b.proposal.SourceSymbol)
	})
	return out[:min(len(out), maxProposals)]
}

// compareFunding puts idle cash before selling a position, then less capital.
func compareFunding(a, b hedge) int {
	if c := cmp.Compare(boolRank(!a.fromCash), boolRank(!b.fromCash)); c != 0 {
		return c
	}
	return a.capitalUSD.Cmp(b.capitalUSD)
}

// compareGain puts the bigger improvement in the worst scenario first, then
// the bigger drop in HHI_factor.
func compareGain(a, b hedge) int {
	if c := cmp.Compare(b.improvement, a.improvement); c != 0 {
		return c
	}
	return cmp.Compare(b.hhiGain, a.hhiGain)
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
