package report

import (
	"bytes"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tizianno/chaos-iol/internal/domain"
)

// update rewrites the golden files: go test ./internal/report -update. Review
// the diff before committing it, because a golden file is what the reader sees.
var update = flag.Bool("update", false, "rewrite the golden files in testdata")

// assertGolden compares got with testdata/name, or rewrites the file with -update.
func assertGolden(t *testing.T, name string, got []byte) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if *update {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatalf("MkdirAll(testdata) error = %v; want nil", err)
		}
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatalf("WriteFile(%s) error = %v; want nil", path, err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile(%s) error = %v; run go test ./internal/report -update to create it", path, err)
	}
	if bytes.Equal(got, want) {
		return
	}
	gotLines, wantLines := strings.Split(string(got), "\n"), strings.Split(string(want), "\n")
	for i := 0; i < max(len(gotLines), len(wantLines)); i++ {
		var g, w string
		if i < len(gotLines) {
			g = gotLines[i]
		}
		if i < len(wantLines) {
			w = wantLines[i]
		}
		if g != w {
			t.Errorf("%s differs at line %d:\n got: %.200q\nwant: %.200q\nrun go test ./internal/report -update if the change is intended", name, i+1, g, w)
			return
		}
	}
}

// noHedgeData is a portfolio that already meets the target, with a coverage
// notice, no false-diversification alert, and no proposals.
func noHedgeData() domain.ReportData {
	return domain.ReportData{
		Attack: domain.AttackResult{
			SchemaVersion:   "1",
			FXRateCCL:       dec("1825.85"),
			BaseCurrency:    domain.USD,
			WorstScenarioID: "fx_jump_25",
			Scenarios: []domain.ScenarioResult{
				{ID: "carry_trap", Name: "FX compression with positive peso rates", ImpactUSD: dec("746.85"), ImpactARS: dec("-2872862.04"), DrawdownUSD: 0.0402, DrawdownARS: -0.1},
				{ID: "fx_jump_25", Name: "CCL jump (+25%)", ImpactUSD: dec("-1095.38"), ImpactARS: dec("5985129.24"), DrawdownUSD: -0.0589, DrawdownARS: 0.2},
				{ID: "us_tech_crash", Name: "US tech sell-off (-18%)", ImpactUSD: dec("-151.81"), ImpactARS: dec("-277183.97"), DrawdownUSD: -0.0082, DrawdownARS: -0.0082},
			},
			Positions: []domain.PositionResult{
				{Symbol: domain.SymbolCashARS, Resolution: domain.ResolvedCatalog, ValueUSD: dec("5476.90"), ValueARS: dec("10000000"), LossShare: 1},
				{Symbol: domain.SymbolCashUSD, Resolution: domain.ResolvedCatalog, ValueUSD: dec("10000"), ValueARS: dec("18258500"), LossShare: 0},
				{Symbol: "IBITD", Resolution: domain.ResolvedFallback, ValueUSD: dec("991.20"), ValueARS: dec("1809783.87"), LossShare: 0},
				{Symbol: "XLED", Resolution: domain.ResolvedHeuristic, ValueUSD: dec("471.45"), ValueARS: dec("860797.62"), LossShare: 0},
			},
			SPOF: domain.SPOF{DominantFactor: domain.FactorFXCCL, HHITicker: 0.55, HHIFactor: 0.64, FDI: 0.09, CollapsingSymbols: []string{}},
			Warnings: []string{
				"23% of the invested value (cash excluded) is in assets that are not in the catalog, so their risk is not measured and the worst scenario may understate the real risk",
				"IBITD is not in the catalog and no naming rule matched: it is treated as having no exposure to any risk factor, so its risk is not measured",
				"XLED is not in the catalog: its profile comes from a naming rule and is only an approximation",
			},
			Assumptions: []string{"Betas and shocks are calibrated assumptions, not predictions. This is a stress test, not investment advice."},
		},
		Antidote: &domain.AntidoteResult{
			Status:    domain.StatusNoHedgeNeeded,
			Proposals: []domain.Proposal{},
			Reason:    "the worst situation we tested already stays within your loss target. Warning: 23% of the invested value (cash excluded) is in assets that are not in the catalog",
		},
	}
}

// alertData is the review portfolio with the false-diversification alert on:
// several tickers that depend on one factor.
func alertData() domain.ReportData {
	data := reviewData()
	data.Attack.SPOF = domain.SPOF{
		DominantFactor:       domain.FactorUSTech,
		HHITicker:            0.1730,
		HHIFactor:            0.7084,
		FDI:                  0.5354,
		FalseDiversification: true,
		CollapsingSymbols:    []string{"AAPL", "AMZN", "GOOGL", "META", "MSFT", "NVDA"},
	}
	return data
}

// Golden files catch a change in what the reader sees that no value test would
// notice: a lost section, a reworded notice, a broken layout. Bug it catches:
// an unintended edit to the report templates.
func TestGolden_Reports(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		data func() domain.ReportData
	}{
		{"review", reviewData},
		{"no-hedge-needed", noHedgeData},
		{"false-diversification", alertData},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			term, html := renderBoth(t, tt.data())
			assertGolden(t, tt.name+".golden.txt", []byte(term))
			assertGolden(t, tt.name+".golden.html", []byte(html))
		})
	}
}

// The ASCII report is what a terminal without UTF-8 gets: the same text with #
// and + for the bars.
func TestGolden_TerminalASCII(t *testing.T) {
	t.Parallel()
	out, err := RenderTerminal(reviewData(), TerminalOptions{ASCII: true})
	if err != nil {
		t.Fatalf("RenderTerminal(ascii) error = %v; want nil", err)
	}
	assertGolden(t, "review.ascii.golden.txt", []byte(out))
}
