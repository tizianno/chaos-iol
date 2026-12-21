package proposal

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/tizianno/chaos-iol/internal/domain"
	"github.com/tizianno/chaos-iol/tools/calibrate/plan"
)

// Episode is a real market move used as evidence for a scenario shock: what the
// factor did over the period, next to the shock the catalog uses.
type Episode struct {
	Name   string
	Factor domain.RiskFactor
	From   time.Time
	To     time.Time
	// Realized is the cumulative return of the factor over the period, as a
	// fraction.
	Realized   float64
	ScenarioID string
	// Shock is the shock the catalog scenario applies to the factor.
	Shock  float64
	Source string
}

// Report is everything the Markdown report shows. A person reads it to decide
// what to adopt, and nothing reads it back.
type Report struct {
	AsOf        time.Time
	Assumptions []string
	Entries     []Entry
	Impact      []FixtureImpact
	Episodes    []Episode
}

// goldSymbol is the asset whose COMMODITIES beta the report singles out, because
// the factor is a broad commodity fund and gold may not move with it.
const goldSymbol = "GLD"

// Markdown renders the report. The entries and the episodes are sorted here, so
// their order in r does not matter. Impact keeps the order it has, and Impact
// already returns it sorted by name.
func (r Report) Markdown() string {
	entries := slices.Clone(r.Entries)
	slices.SortFunc(entries, func(a, b Entry) int { return strings.Compare(a.Symbol, b.Symbol) })

	var b strings.Builder
	fmt.Fprintf(&b, "# Calibration proposal\n\n")
	fmt.Fprintf(&b, "Data up to %s. This is a proposal for review: nothing in `internal/catalog/data` was changed. ", r.AsOf.UTC().Format(time.DateOnly))
	fmt.Fprintf(&b, "Betas are assumptions estimated from past data, not predictions.\n\n")

	writeAssumptions(&b, r.Assumptions)
	writeSummary(&b, entries)
	writeChanges(&b, entries)
	writeFit(&b, entries)
	writeSensitivity(&b, entries)
	writeGold(&b, entries)
	writeImpact(&b, r.Impact)
	writeEpisodes(&b, r.Episodes)
	writeWarnings(&b, entries)
	return b.String()
}

func writeAssumptions(b *strings.Builder, assumptions []string) {
	fmt.Fprintf(b, "## Assumptions\n\n")
	if len(assumptions) == 0 {
		fmt.Fprintf(b, "None were listed.\n\n")
		return
	}
	for _, a := range assumptions {
		fmt.Fprintf(b, "- %s\n", cell(a))
	}
	fmt.Fprintf(b, "\n")
}

func writeSummary(b *strings.Builder, entries []Entry) {
	fmt.Fprintf(b, "## Summary\n\n")
	counts := map[plan.Method]int{}
	var kept []string
	flagged, flaggedAssets := 0, 0
	for _, e := range entries {
		counts[e.Method]++
		if e.Kept {
			kept = append(kept, e.Symbol)
			continue
		}
		n := 0
		for _, c := range e.Changes() {
			if c.Flagged {
				n++
			}
		}
		flagged += n
		if n > 0 {
			flaggedAssets++
		}
	}
	rows := [][]string{}
	for _, m := range []plan.Method{plan.MethodRegression, plan.MethodIdentity, plan.MethodDefinition, plan.MethodAnalytical, plan.MethodAlias, plan.MethodKeep} {
		if counts[m] > 0 {
			rows = append(rows, []string{string(m), fmt.Sprint(counts[m])})
		}
	}
	table(b, []string{"Method", "Assets"}, rows)
	if len(kept) > 0 {
		fmt.Fprintf(b, "Kept with their catalog betas: %s.\n\n", strings.Join(kept, ", "))
	}
	fmt.Fprintf(b, "Betas that change by more than %.2f: %d, in %d assets.\n\n", DiffThreshold, flagged, flaggedAssets)
}

func writeChanges(b *strings.Builder, entries []Entry) {
	fmt.Fprintf(b, "## Changes against the catalog\n\n")
	rows := [][]string{}
	for _, e := range entries {
		for _, c := range e.Changes() {
			if c.Delta == 0 {
				continue // the report lists what changes; the JSON has every beta
			}
			flag := ""
			if c.Flagged {
				flag = "**yes**"
			}
			rows = append(rows, []string{e.Symbol, string(e.Method), string(c.Factor), num(c.Current), num(c.Proposed), signed(c.Delta), flag})
		}
	}
	if len(rows) == 0 {
		fmt.Fprintf(b, "No beta changes.\n\n")
	} else {
		table(b, []string{"Asset", "Method", "Factor", "Catalog", "Proposed", "Change", fmt.Sprintf("Over %.2f", DiffThreshold)}, rows)
	}
	for _, e := range entries {
		if len(e.Clamped) > 0 {
			fmt.Fprintf(b, "%s: a beta was cut to the catalog limit of %.0f on %s.\n\n", e.Symbol, plan.BetaLimit, joinFactors(e.Clamped))
		}
	}
}

func writeFit(b *strings.Builder, entries []Entry) {
	fmt.Fprintf(b, "## Regression fit\n\n")
	fmt.Fprintf(b, "R2 out of sample is measured on the last 30%% of the weeks, which the choice of the penalty never used. A negative value means the fit does worse than the mean.\n\n")
	rows := [][]string{}
	for _, e := range entries {
		if e.Method != plan.MethodRegression || len(e.Windows) == 0 || e.Windows[0].Error != "" {
			continue
		}
		w := e.Windows[0]
		note := ""
		if w.R2OutOfSample < 0 {
			note = "worse than the mean out of sample"
		}
		rows = append(rows, []string{e.Symbol, e.Ticker, fmt.Sprint(w.Years), fmt.Sprint(w.Weeks), fmt.Sprintf("%g", w.Lambda), fmt.Sprintf("%.3f", w.R2InSample), fmt.Sprintf("%.3f", w.R2OutOfSample), note})
	}
	if len(rows) == 0 {
		fmt.Fprintf(b, "No regression was run.\n\n")
		return
	}
	table(b, []string{"Asset", "Series", "Window (years)", "Weeks", "Penalty", "R2 in sample", "R2 out of sample", "Note"}, rows)
}

func writeSensitivity(b *strings.Builder, entries []Entry) {
	fmt.Fprintf(b, "## Window sensitivity\n\n")
	years := windowYears(entries)
	if len(years) == 0 {
		fmt.Fprintf(b, "No window was calibrated.\n\n")
		return
	}
	fmt.Fprintf(b, "A beta that moves by more than %.2f between windows is not stable, and the proposal for it should be read with care.\n\n", DiffThreshold)
	header := []string{"Asset", "Factor"}
	for _, y := range years {
		header = append(header, fmt.Sprintf("%dy", y))
	}
	header = append(header, "Spread", fmt.Sprintf("Over %.2f", DiffThreshold))
	rows := [][]string{}
	var failures []string
	for _, e := range entries {
		if e.Method != plan.MethodRegression {
			continue
		}
		for _, w := range e.Windows {
			if w.Error != "" {
				failures = append(failures, fmt.Sprintf("%s, %d years: %s", e.Symbol, w.Years, cell(w.Error)))
			}
		}
		for _, f := range domain.AllFactors {
			row := []string{e.Symbol, string(f)}
			lo, hi, n := math.Inf(1), math.Inf(-1), 0
			for _, y := range years {
				v, ok := windowBeta(e, y, f)
				if !ok {
					row = append(row, "n/a")
					continue
				}
				row = append(row, num(v))
				lo, hi, n = math.Min(lo, v), math.Max(hi, v), n+1
			}
			if n == 0 || (lo == 0 && hi == 0) { // a factor the asset never touches is noise
				continue
			}
			spread := round(hi-lo, betaDecimals)
			flag := ""
			if spread > DiffThreshold {
				flag = "**yes**"
			}
			rows = append(rows, append(row, num(spread), flag))
		}
	}
	if len(rows) > 0 {
		table(b, header, rows)
	}
	if len(failures) > 0 {
		fmt.Fprintf(b, "Windows that could not be calibrated:\n\n")
		for _, f := range failures {
			fmt.Fprintf(b, "- %s\n", f)
		}
		fmt.Fprintf(b, "\n")
	}
}

// windowYears lists every window length present, longest first.
func windowYears(entries []Entry) []int {
	var years []int
	for _, e := range entries {
		if e.Method != plan.MethodRegression {
			continue
		}
		for _, w := range e.Windows {
			if !slices.Contains(years, w.Years) {
				years = append(years, w.Years)
			}
		}
	}
	slices.SortFunc(years, func(a, b int) int { return b - a })
	return years
}

func windowBeta(e Entry, years int, f domain.RiskFactor) (float64, bool) {
	for _, w := range e.Windows {
		if w.Years == years && w.Error == "" {
			v, ok := w.Betas[f]
			return v, ok
		}
	}
	return 0, false
}

func writeGold(b *strings.Builder, entries []Entry) {
	i := slices.IndexFunc(entries, func(e Entry) bool { return e.Symbol == goldSymbol })
	if i < 0 {
		return
	}
	e := entries[i]
	fmt.Fprintf(b, "## Gold versus commodities\n\n")
	if e.Kept {
		fmt.Fprintf(b, "%s has no proposal (%s), so the question stays open.\n\n", goldSymbol, strings.Join(e.Warnings, "; "))
		return
	}
	fmt.Fprintf(b, "%s is regressed with COMMODITIES, which is the return of a broad commodity fund. ", goldSymbol)
	fmt.Fprintf(b, "Its COMMODITIES beta is %s in the catalog and %s in the proposal.", num(e.Current[domain.FactorCommodities]), num(e.Proposed[domain.FactorCommodities]))
	var per []string
	for _, w := range e.Windows {
		if v, ok := w.Betas[domain.FactorCommodities]; ok && w.Error == "" {
			per = append(per, fmt.Sprintf("%dy %s", w.Years, num(v)))
		}
	}
	if len(per) > 0 {
		fmt.Fprintf(b, " By window: %s.", strings.Join(per, ", "))
	}
	fmt.Fprintf(b, "\n\nA large gap means gold does not move with that basket. The choice is between keeping %s on COMMODITIES with a documented override, or adding a separate gold factor in a later version. It is not decided here.\n\n", goldSymbol)
}

func writeImpact(b *strings.Builder, impact []FixtureImpact) {
	fmt.Fprintf(b, "## Impact on the sample portfolios\n\n")
	if len(impact) == 0 {
		fmt.Fprintf(b, "No portfolio was evaluated.\n\n")
		return
	}
	fmt.Fprintf(b, "Each portfolio is stress-tested with the catalog betas and with the proposed ones. The hedge is the best proposal in CASH_INJECTION mode with the default target.\n\n")
	for _, f := range impact {
		fmt.Fprintf(b, "### %s\n\n", cell(f.Name))
		var changes []string
		if f.AlertFlipped() {
			changes = append(changes, fmt.Sprintf("the false-diversification alert goes from %s to %s", yesNo(f.Before.FalseDiversification), yesNo(f.After.FalseDiversification)))
		}
		if f.WorstChanged() {
			changes = append(changes, fmt.Sprintf("the worst scenario changes from %s to %s", f.Before.WorstScenarioID, f.After.WorstScenarioID))
		}
		if f.TopAntidoteChanged() {
			changes = append(changes, "the best antidote or the hedge status changes")
		}
		if len(changes) > 0 {
			fmt.Fprintf(b, "**Changed:** %s.\n\n", strings.Join(changes, "; "))
		}
		bf, af := f.Before, f.After
		table(b, []string{"", "Catalog betas", "Proposed betas"}, [][]string{
			{"Worst scenario", fmt.Sprintf("%s (%s)", bf.WorstScenarioID, pct(bf.WorstDrawdown)), fmt.Sprintf("%s (%s)", af.WorstScenarioID, pct(af.WorstDrawdown))},
			{"Dominant factor", string(bf.DominantFactor), string(af.DominantFactor)},
			{"HHI by factor", fmt.Sprintf("%.4f", bf.HHIFactor), fmt.Sprintf("%.4f", af.HHIFactor)},
			{"FDI", fmt.Sprintf("%.4f", bf.FDI), fmt.Sprintf("%.4f", af.FDI)},
			{"False-diversification alert", yesNo(bf.FalseDiversification), yesNo(af.FalseDiversification)},
			{"Hedge status", string(bf.Hedge.Status), string(af.Hedge.Status)},
			{"Antidotes, best first", list(bf.Hedge.Antidotes), list(af.Hedge.Antidotes)},
			{"Best hedge amount (USD)", amount(bf.Hedge), amount(af.Hedge)},
		})
		rows := [][]string{}
		for _, s := range f.Scenarios {
			rows = append(rows, []string{s.ID, pct(s.Before), pct(s.After)})
		}
		table(b, []string{"Scenario", "Catalog betas", "Proposed betas"}, rows)
	}
}

func writeEpisodes(b *strings.Builder, episodes []Episode) {
	fmt.Fprintf(b, "## Historical episodes\n\n")
	if len(episodes) == 0 {
		fmt.Fprintf(b, "No episode was measured.\n\n")
		return
	}
	fmt.Fprintf(b, "What each factor did in a real episode, next to the shock the catalog scenario applies. The scenario shocks stay as round numbers; this is the evidence for them.\n\n")
	sorted := slices.Clone(episodes)
	slices.SortFunc(sorted, func(a, c Episode) int {
		if x := strings.Compare(a.ScenarioID, c.ScenarioID); x != 0 {
			return x
		}
		if x := strings.Compare(string(a.Factor), string(c.Factor)); x != 0 {
			return x
		}
		return strings.Compare(a.Name, c.Name)
	})
	rows := [][]string{}
	for _, e := range sorted {
		period := fmt.Sprintf("%s to %s", e.From.UTC().Format(time.DateOnly), e.To.UTC().Format(time.DateOnly))
		rows = append(rows, []string{cell(e.Name), string(e.Factor), period, pct(e.Realized), e.ScenarioID, pct(e.Shock), cell(e.Source)})
	}
	table(b, []string{"Episode", "Factor", "Period", "Realized", "Scenario", "Scenario shock", "Source"}, rows)
}

func writeWarnings(b *strings.Builder, entries []Entry) {
	var lines []string
	for _, e := range entries {
		for _, w := range e.Warnings {
			lines = append(lines, fmt.Sprintf("- %s: %s", e.Symbol, cell(w)))
		}
	}
	if len(lines) == 0 {
		return
	}
	fmt.Fprintf(b, "## Warnings\n\n%s\n", strings.Join(lines, "\n"))
}

// table writes a Markdown table followed by a blank line.
func table(b *strings.Builder, header []string, rows [][]string) {
	fmt.Fprintf(b, "| %s |\n", strings.Join(header, " | "))
	sep := make([]string, len(header))
	for i := range sep {
		sep[i] = "---"
	}
	fmt.Fprintf(b, "| %s |\n", strings.Join(sep, " | "))
	for _, r := range rows {
		fmt.Fprintf(b, "| %s |\n", strings.Join(r, " | "))
	}
	fmt.Fprintf(b, "\n")
}

// cell makes free text safe inside a table cell or a list item: a pipe would
// start a new column and a line break would end the row.
func cell(s string) string {
	return strings.NewReplacer("|", `\|`, "\r\n", " ", "\n", " ", "\r", " ").Replace(s)
}

func num(v float64) string { return fmt.Sprintf("%.2f", v+0) }

func signed(v float64) string { return fmt.Sprintf("%+.2f", v+0) }

// pct shows a fraction as a percentage. It rounds first so that a tiny negative
// value does not print as -0.0%.
func pct(v float64) string { return fmt.Sprintf("%.1f%%", round(v*100, 1)) }

func yesNo(v bool) string {
	if v {
		return "yes"
	}
	return "no"
}

func list(symbols []string) string {
	if len(symbols) == 0 {
		return "none"
	}
	return strings.Join(symbols, ", ")
}

func amount(h Hedge) string {
	if h.TopAmountUSD == "" {
		return "none"
	}
	if h.TopPartial {
		return h.TopAmountUSD + " (partial)"
	}
	return h.TopAmountUSD
}

func joinFactors(fs []domain.RiskFactor) string {
	names := make([]string, len(fs))
	for i, f := range fs {
		names[i] = string(f)
	}
	return strings.Join(names, ", ")
}
