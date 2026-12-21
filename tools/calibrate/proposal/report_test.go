package proposal

import (
	"flag"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tizianno/chaos-iol/internal/domain"
	"github.com/tizianno/chaos-iol/tools/calibrate/fit"
	"github.com/tizianno/chaos-iol/tools/calibrate/plan"
)

var update = flag.Bool("update", false, "rewrite the golden report")

func commoditiesTarget() plan.Target {
	return plan.Target{
		Symbol: "GLD", Method: plan.MethodRegression, Native: domain.USD, Ticker: "GLD",
		Regressors: []domain.RiskFactor{domain.FactorCommodities, domain.FactorUSBroad, domain.FactorUSTech},
	}
}

func sampleReport() Report {
	nvda := Regression(usdTarget(), betas{domain.FactorUSTech: 1.45, domain.FactorUSBroad: 0.25, domain.FactorFXCCL: 0}, []fit.WindowResult{
		window(5, 0.8123, 0.55, 0.26, 1.46),
		window(3, 0.79, 0.5, 0.31, 1.2),
		{Years: 2, Err: fit.ErrTooFewWeeks},
	})
	gld := Regression(commoditiesTarget(), betas{domain.FactorCommodities: 0.9, domain.FactorFXCCL: 0}, []fit.WindowResult{
		window(5, 0.3, -0.1, 0.4, 0.1, 0),
		window(3, 0.35, 0.05, 0.6, 0.1, 0),
		window(2, 0.4, 0.1, 0.1, 0.1, 0),
	})
	alua := Kept(plan.Target{Symbol: "ALUA", Method: plan.MethodKeep, Native: domain.ARS}, betas{domain.FactorFXCCL: 1}, "no ADR | no series\nsecond line")
	lecap := Analytical(plan.Target{Symbol: "S29E7", Method: plan.MethodAnalytical, Native: domain.ARS, Note: "duration"},
		betas{domain.FactorFXCCL: 0, domain.FactorARSRates: 0.85}, 0.08, "1 month")
	al30 := Fixed(plan.Target{Symbol: "AL30", Method: plan.MethodDefinition, Native: domain.USD, Fixed: betas{domain.FactorARSovereign: 1}},
		betas{domain.FactorARSovereign: 1, domain.FactorFXCCL: 0})
	clamped := Regression(usdTarget(), betas{}, []fit.WindowResult{window(5, 0.5, 0.3, 0.2, 7)})
	clamped.Symbol = "WILD"

	return Report{
		AsOf:        time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC),
		Assumptions: []string{"QQQ is the proxy of US_TECH.", "Argentine shares use the CCL pass-through 1 + gamma."},
		Entries:     []Entry{nvda, gld, alua, lecap, al30, clamped},
		Impact: []FixtureImpact{{
			Name: "tech-heavy",
			Before: Snapshot{
				WorstScenarioID: "us_tech_crash", WorstDrawdown: -0.1875, DominantFactor: domain.FactorUSTech,
				HHIFactor: 0.9, FDI: 0.73, FalseDiversification: true,
				Hedge: Hedge{Status: domain.StatusProposals, Antidotes: []string{"GLD", "SPY"}, TopAmountUSD: "1714.29"},
			},
			After: Snapshot{
				WorstScenarioID: "ars_devaluation", WorstDrawdown: -0.0004, DominantFactor: domain.FactorUSBroad,
				HHIFactor: 0.5, FDI: 0.33, FalseDiversification: false,
				Hedge: Hedge{Status: domain.StatusNoHedgeNeeded, Antidotes: []string{}},
			},
			Scenarios: []ScenarioDelta{
				{ID: "ars_devaluation", Before: 0, After: -0.0004},
				{ID: "us_tech_crash", Before: -0.1875, After: -0.05},
			},
		}},
		Episodes: []Episode{
			{Name: "2022 tech", Factor: domain.FactorUSTech, From: time.Date(2022, 1, 3, 0, 0, 0, 0, time.UTC), To: time.Date(2022, 12, 30, 0, 0, 0, 0, time.UTC),
				Realized: -0.33, ScenarioID: "us_tech_crash", Shock: -0.18, Source: "Tiingo QQQ"},
			{Name: "2020 oil", Factor: domain.FactorCommodities, From: time.Date(2020, 1, 6, 0, 0, 0, 0, time.UTC), To: time.Date(2020, 4, 20, 0, 0, 0, 0, time.UTC),
				Realized: -0.28, ScenarioID: "commodity_crash", Shock: -0.25, Source: "Tiingo DBC"},
		},
	}
}

func TestMarkdownGolden(t *testing.T) {
	t.Parallel()
	got := sampleReport().Markdown()
	const path = "testdata/report.golden.md"
	if *update {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatalf("write golden: %v", err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read golden: %v (run go test ./tools/calibrate/proposal -update)", err)
	}
	if got != string(want) {
		t.Errorf("report differs from %s; run with -update and review the diff\n--- got ---\n%s", path, got)
	}
}

// Bug it catches: a report that changes with the order the caller built its
// slices in, so two runs on the same data would not diff cleanly.
func TestMarkdownIgnoresInputOrder(t *testing.T) {
	t.Parallel()
	a := sampleReport()
	b := sampleReport()
	slices.Reverse(b.Entries)
	slices.Reverse(b.Episodes)
	if a.Markdown() != b.Markdown() {
		t.Error("the report depends on the order of entries or episodes")
	}
}

// Bug it catches: free text with a pipe or a line break breaking a table row.
func TestMarkdownEscapesFreeText(t *testing.T) {
	t.Parallel()
	out := sampleReport().Markdown()
	if !strings.Contains(out, `- ALUA: no ADR \| no series second line`) {
		t.Errorf("warning was not escaped onto one line:\n%s", out)
	}
	r := Report{Entries: []Entry{Regression(usdTarget(), betas{}, []fit.WindowResult{window(5, 0.5, 0.3, 0.2, 1), {Years: 3, Err: errString("a | b\nc")}})}}
	if !strings.Contains(r.Markdown(), `- NVDA, 3 years: a \| b c`) {
		t.Errorf("window error was not escaped:\n%s", r.Markdown())
	}
}

type errString string

func (e errString) Error() string { return string(e) }

func TestMarkdownFlagsOnlyChangesOverTheThreshold(t *testing.T) {
	t.Parallel()
	out := sampleReport().Markdown()
	lines := map[string]string{}
	for _, l := range strings.Split(out, "\n") {
		lines[l] = l
	}
	tests := []struct {
		name    string
		prefix  string
		flagged bool
	}{
		// 0.85 to 0.08 is a change of -0.77.
		{name: "large change", prefix: "| S29E7 | analytical | ARS_RATES | 0.85 | 0.08 | -0.77 |", flagged: true},
		// 0.25 to 0.26 is +0.01.
		{name: "small change", prefix: "| NVDA | regression | US_BROAD | 0.25 | 0.26 | +0.01 |", flagged: false},
		// 0.9 to 0.4 is -0.5.
		{name: "gold", prefix: "| GLD | regression | COMMODITIES | 0.90 | 0.40 | -0.50 |", flagged: true},
	}
	for _, tt := range tests {
		var found string
		for l := range lines {
			if strings.HasPrefix(l, tt.prefix) {
				found = l
			}
		}
		if found == "" {
			t.Errorf("%s: no row starts with %q\n%s", tt.name, tt.prefix, out)
			continue
		}
		if got := strings.HasSuffix(found, "**yes** |"); got != tt.flagged {
			t.Errorf("%s: row %q flagged = %v; want %v", tt.name, found, got, tt.flagged)
		}
	}
}

// A spread of exactly the threshold between windows is not flagged, one cent
// above it is. With 5 and 3 year betas of 1.00 and 0.70 the spread is 0.30.
func TestMarkdownSensitivitySpreadBoundary(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		second  float64
		flagged bool
	}{
		{name: "exactly the threshold", second: 0.7, flagged: false},
		{name: "one cent above", second: 0.69, flagged: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e := Regression(usdTarget(), betas{}, []fit.WindowResult{window(5, 0.5, 0.3, 0, 1), window(3, 0.5, 0.3, 0, tt.second)})
			out := Report{Entries: []Entry{e}}.Markdown()
			var row string
			for _, l := range strings.Split(out, "\n") {
				if strings.HasPrefix(l, "| NVDA | US_TECH |") {
					row = l
				}
			}
			if row == "" {
				t.Fatalf("no sensitivity row for US_TECH:\n%s", out)
			}
			if got := strings.HasSuffix(row, "**yes** |"); got != tt.flagged {
				t.Errorf("row %q flagged = %v; want %v", row, got, tt.flagged)
			}
		})
	}
}

func TestMarkdownGoldSection(t *testing.T) {
	t.Parallel()
	with := sampleReport().Markdown()
	for _, want := range []string{"## Gold versus commodities", "0.90 in the catalog and 0.40 in the proposal", "By window: 5y 0.40, 3y 0.60, 2y 0.10."} {
		if !strings.Contains(with, want) {
			t.Errorf("gold section misses %q", want)
		}
	}
	without := Report{Entries: []Entry{Fixed(plan.Target{Symbol: "AL30", Method: plan.MethodDefinition, Native: domain.USD, Fixed: betas{}}, betas{})}}.Markdown()
	if strings.Contains(without, "Gold versus commodities") {
		t.Error("gold section appears without GLD")
	}
	kept := Report{Entries: []Entry{Kept(plan.Target{Symbol: "GLD", Method: plan.MethodRegression}, betas{}, "no data")}}.Markdown()
	if !strings.Contains(kept, "GLD has no proposal (no data)") {
		t.Errorf("kept GLD not explained:\n%s", kept)
	}
}

// Bug it catches: listing betas that did not change as if they were changes.
func TestMarkdownOmitsUnchangedBetas(t *testing.T) {
	t.Parallel()
	out := sampleReport().Markdown()
	if strings.Contains(out, "| AL30 |") {
		t.Errorf("AL30 has the same beta in the catalog and the proposal, but appears in the report:\n%s", out)
	}
}

func TestMarkdownImpactAndNegativeZero(t *testing.T) {
	t.Parallel()
	out := sampleReport().Markdown()
	for _, want := range []string{
		"**Changed:** the false-diversification alert goes from yes to no; the worst scenario changes from us_tech_crash to ars_devaluation; the best antidote or the hedge status changes.",
		"| Worst scenario | us_tech_crash (-18.8%) | ars_devaluation (0.0%) |",
		"| False-diversification alert | yes | no |",
		"| Best hedge amount (USD) | 1714.29 | none |",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("report misses %q", want)
		}
	}
	if strings.Contains(out, "-0.0%") || strings.Contains(out, "-0.00 ") {
		t.Errorf("report has a negative zero:\n%s", out)
	}
}

func TestMarkdownOfAnEmptyReport(t *testing.T) {
	t.Parallel()
	out := Report{AsOf: time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)}.Markdown()
	for _, want := range []string{"Data up to 2026-12-12", "None were listed.", "No beta changes.", "No regression was run.", "No portfolio was evaluated.", "No episode was measured."} {
		if !strings.Contains(out, want) {
			t.Errorf("empty report misses %q", want)
		}
	}
}

// The note appears only below zero: an R2 of exactly 0 is as good as the mean.
func TestMarkdownFitNoteBoundary(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		oos  float64
		note bool
	}{
		{name: "zero", oos: 0},
		{name: "slightly negative", oos: -0.001, note: true},
		{name: "positive", oos: 0.2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e := Regression(usdTarget(), betas{}, []fit.WindowResult{window(5, 0.5, tt.oos, 0.2, 1)})
			got := strings.Contains(Report{Entries: []Entry{e}}.Markdown(), "worse than the mean out of sample")
			if got != tt.note {
				t.Errorf("note shown = %v; want %v", got, tt.note)
			}
		})
	}
}

// Bug it catches: a failed base window printed as a fit with 0 weeks and
// zeros, which a reader would take for a real result.
func TestMarkdownSkipsAFailedBaseWindowInTheFit(t *testing.T) {
	t.Parallel()
	e := Regression(usdTarget(), betas{}, []fit.WindowResult{{Years: 5, Err: fit.ErrTooFewWeeks}, window(3, 0.5, 0.3, 0.2, 1)})
	out := Report{Entries: []Entry{e}}.Markdown()
	if strings.Contains(out, "| NVDA | NVDA |") {
		t.Errorf("a fit row was printed for a failed base window:\n%s", out)
	}
	if !strings.Contains(out, "- NVDA: the base window failed") {
		t.Errorf("the failure is not in the warnings:\n%s", out)
	}
}

func TestAmountMarksAPartialHedge(t *testing.T) {
	t.Parallel()
	tests := []struct {
		hedge Hedge
		want  string
	}{
		{Hedge{TopAmountUSD: "5.00"}, "5.00"},
		{Hedge{TopAmountUSD: "5.00", TopPartial: true}, "5.00 (partial)"},
		{Hedge{}, "none"},
	}
	for _, tt := range tests {
		if got := amount(tt.hedge); got != tt.want {
			t.Errorf("amount(%+v) = %q; want %q", tt.hedge, got, tt.want)
		}
	}
}
