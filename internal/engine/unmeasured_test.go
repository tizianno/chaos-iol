package engine

import (
	"strings"
	"testing"

	"github.com/tizianno/chaos-iol/internal/domain"
)

func resolved(h holding, r domain.Resolution) holding {
	h.profile.Resolution = r
	return h
}

func TestUnmeasuredShare(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		lines []Line
		want  float64
	}{
		{"cash is not invested value", []Line{
			{Symbol: "CASH_USD", ValueUSD: dec("5000")},
			{Symbol: "AAA", ValueUSD: dec("300"), Profile: domain.AssetProfile{Resolution: domain.ResolvedFallback}},
			{Symbol: "BBB", ValueUSD: dec("700"), Profile: domain.AssetProfile{Resolution: domain.ResolvedCatalog}},
		}, 0.30},
		{"a heuristic profile is an approximation, not unmeasured", []Line{
			{Symbol: "AAA", ValueUSD: dec("100"), Profile: domain.AssetProfile{Resolution: domain.ResolvedHeuristic}},
			{Symbol: "BBB", ValueUSD: dec("100"), Profile: domain.AssetProfile{Resolution: domain.ResolvedCatalog}},
		}, 0},
		{"only cash", []Line{{Symbol: "CASH_ARS", ValueUSD: dec("100")}}, 0},
		{"everything unknown", []Line{
			{Symbol: "AAA", ValueUSD: dec("100"), Profile: domain.AssetProfile{Resolution: domain.ResolvedFallback}},
		}, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := UnmeasuredShare(tt.lines); !near(got, tt.want) {
				t.Errorf("UnmeasuredShare(%s) = %v; want %v", tt.name, got, tt.want)
			}
		})
	}
}

// Bug it catches: a portfolio of mostly unknown assets reported "no hedge
// needed" with the caveat only in a per-symbol warning at the bottom.
func TestWarnings_CoverageNoticeComesFirstAndOnlyAboveTheLimit(t *testing.T) {
	t.Parallel()

	build := func(unknown, known string) book {
		return testBook(
			resolved(line("AAA", domain.USD, unknown, "0", nil), domain.ResolvedFallback),
			resolved(line("BBB", domain.USD, known, "0", nil), domain.ResolvedCatalog),
		)
	}
	over := build("400", "600")
	got := warnings(over, make([]bool, len(over.holdings)))
	if len(got) != 2 || got[0] != UnmeasuredNotice(0.40) || !strings.HasPrefix(got[0], "40% of the invested value") {
		t.Errorf("warnings(40%% unknown) = %q; want the coverage notice first, then the AAA warning", got)
	}
	// Exactly at the limit is not above it: only the per-symbol warning remains.
	at := build("300", "700")
	got = warnings(at, make([]bool, len(at.holdings)))
	if len(got) != 1 || !strings.HasPrefix(got[0], "AAA is not in the catalog") {
		t.Errorf("warnings(30%% unknown) = %q; want only the AAA warning", got)
	}
}
