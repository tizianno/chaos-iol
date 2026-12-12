package antidote

import (
	"slices"
	"strings"
	"testing"

	"github.com/shopspring/decimal"

	"github.com/tizianno/chaos-iol/internal/domain"
)

func h(antidote, source string, mods ...func(*hedge)) hedge {
	out := hedge{
		proposal:    domain.Proposal{Antidote: antidote, SourceSymbol: source},
		reachesTau:  true,
		improvement: 0.04,
		hhiGain:     0.10,
	}
	for _, m := range mods {
		m(&out)
	}
	return out
}

func order(hs []hedge) string {
	var parts []string
	for _, x := range hs {
		parts = append(parts, x.proposal.Antidote+"<"+x.proposal.SourceSymbol)
	}
	return strings.Join(parts, " ")
}

// Each case puts two hedges that differ in one criterion only, the worse one
// first in the input, and checks that the criterion decides.
func TestRankHedges_EachCriterionDecides(t *testing.T) {
	t.Parallel()

	partial := func(x *hedge) { x.reachesTau = false }
	notCash := func(x *hedge) { x.fromCash = false }
	cash := func(x *hedge) { x.fromCash = true }
	capital := func(s string) func(*hedge) { return func(x *hedge) { x.capitalUSD = decimal.RequireFromString(s) } }
	improve := func(v float64) func(*hedge) { return func(x *hedge) { x.improvement = v } }
	hhi := func(v float64) func(*hedge) { return func(x *hedge) { x.hhiGain = v } }

	tests := []struct {
		name string
		in   []hedge
		want string
	}{
		{"reaching tau beats partial", []hedge{h("A", "x", partial), h("B", "x")}, "B<x A<x"},
		{"cash beats selling a position", []hedge{h("A", "NVDA", notCash), h("B", "CASH_USD", cash)}, "B<CASH_USD A<NVDA"},
		{"less new capital", []hedge{h("A", "x", capital("500")), h("B", "x", capital("300"))}, "B<x A<x"},
		{"bigger improvement", []hedge{h("A", "x", improve(0.03)), h("B", "x", improve(0.05))}, "B<x A<x"},
		{"bigger concentration drop", []hedge{h("A", "x", hhi(0.05)), h("B", "x", hhi(0.20))}, "B<x A<x"},
		{"antidote symbol", []hedge{h("B", "x"), h("A", "x")}, "A<x B<x"},
		{"source symbol", []hedge{h("A", "NVDA"), h("A", "AAPL")}, "A<AAPL A<NVDA"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := order(rankHedges(tt.in)); got != tt.want {
				t.Errorf("rankHedges(%s) = %q; want %q", tt.name, got, tt.want)
			}
		})
	}
}

// The funding source only decides first among hedges that reach tau. Among
// partial ones the bigger improvement decides, so a cash swap that barely moves
// the drawdown cannot be proposal #1 (tech-heavy: cash +0.0011 vs NVDA +0.0306).
func TestRankHedges_PartialHedgesRankByImprovementBeforeFunding(t *testing.T) {
	t.Parallel()
	partial := func(x *hedge) { x.reachesTau = false }
	cash := func(x *hedge) { x.fromCash = true }
	improve := func(v float64) func(*hedge) { return func(x *hedge) { x.improvement = v } }
	hhi := func(v float64) func(*hedge) { return func(x *hedge) { x.hhiGain = v } }
	capital := func(s string) func(*hedge) { return func(x *hedge) { x.capitalUSD = decimal.RequireFromString(s) } }
	tests := []struct {
		name string
		in   []hedge
		want string
	}{
		{"partial: improvement beats cash", []hedge{h("A", "CASH_USD", partial, cash, improve(0.0011)), h("B", "NVDA", partial, improve(0.0306))}, "B<NVDA A<CASH_USD"},
		{"partial: same improvement, bigger HHI drop beats cash", []hedge{h("A", "CASH_USD", partial, cash, hhi(0.05)), h("B", "NVDA", partial, hhi(0.20))}, "B<NVDA A<CASH_USD"},
		{"partial: same gains, cash beats position", []hedge{h("A", "NVDA", partial), h("B", "CASH_USD", partial, cash)}, "B<CASH_USD A<NVDA"},
		{"partial: same gains and funding, less capital", []hedge{h("A", "x", partial, capital("500")), h("B", "x", partial, capital("300"))}, "B<x A<x"},
		{"reaching tau: cash beats a bigger improvement", []hedge{h("A", "NVDA", improve(0.06)), h("B", "CASH_USD", cash, improve(0.0501))}, "B<CASH_USD A<NVDA"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := order(rankHedges(tt.in)); got != tt.want {
				t.Errorf("rankHedges(%s) = %q; want %q", tt.name, got, tt.want)
			}
		})
	}
}

// An earlier criterion wins over every later one: a hedge that reaches tau
// beats one that is cheaper, bigger, and better in every other way.
func TestRankHedges_EarlierCriterionWins(t *testing.T) {
	t.Parallel()

	good := h("B", "x", func(x *hedge) { x.capitalUSD = decimal.RequireFromString("900") })
	better := h("A", "x", func(x *hedge) { x.reachesTau = false; x.improvement = 0.5; x.hhiGain = 0.9 })
	if got := order(rankHedges([]hedge{better, good})); got != "B<x A<x" {
		t.Errorf("rankHedges() = %q; want the hedge that reaches tau first", got)
	}
}

func TestRankHedges_KeepsThreeAndDoesNotDependOnInputOrder(t *testing.T) {
	t.Parallel()

	in := []hedge{h("E", "x"), h("C", "x"), h("A", "x"), h("D", "x"), h("B", "x")}
	want := "A<x B<x C<x"
	if got := order(rankHedges(in)); got != want {
		t.Errorf("rankHedges() = %q; want %q", got, want)
	}
	slices.Reverse(in)
	if got := order(rankHedges(in)); got != want {
		t.Errorf("rankHedges(reversed) = %q; want %q", got, want)
	}
	if got := rankHedges(nil); len(got) != 0 {
		t.Errorf("rankHedges(nil) = %v; want empty", got)
	}
}

func TestNoViableReason(t *testing.T) {
	t.Parallel()

	if got := noViableReason(tally{hurtsAnother: 3, cannotReachTau: 5}); !strings.Contains(got, "3 would hurt another scenario") || !strings.Contains(got, "5 do not return more than the target") {
		t.Errorf("noViableReason() = %q; want both reasons with their counts", got)
	}
	if got := noViableReason(tally{nothingToSpend: 1}); !strings.Contains(got, "budget leaves nothing to spend") {
		t.Errorf("noViableReason(budget) = %q; want the budget reason", got)
	}
	if got := noViableReason(tally{}); got == "" {
		t.Error("noViableReason(empty) = \"\"; want a generic reason")
	}
}
