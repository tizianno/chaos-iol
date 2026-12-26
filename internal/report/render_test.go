package report

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/shopspring/decimal"

	"github.com/tizianno/chaos-iol/internal/domain"
)

func dec(s string) decimal.Decimal { return decimal.RequireFromString(s) }

const longWarning = "MYTECH is not in the catalog and no naming rule matched: it is treated as having " +
	"no exposure to any risk factor, so its risk is not measured by this stress test at all"

// reviewData has a worst scenario, a gaining scenario, a known and an unknown
// asset, and two proposals: a partial one with no quote, and a complete one.
func reviewData() domain.ReportData {
	return domain.ReportData{
		Attack: domain.AttackResult{
			SchemaVersion:   "1",
			FXRateCCL:       dec("1762"),
			BaseCurrency:    domain.USD,
			WorstScenarioID: "us_tech_crash",
			Scenarios: []domain.ScenarioResult{
				{ID: "fx_jump_25", Name: "CCL jump (+25%)", ImpactUSD: dec("0"), ImpactARS: dec("4405000"), DrawdownUSD: 0, DrawdownARS: 0.25},
				{ID: "us_tech_crash", Name: "US tech sell-off (-18%)", ImpactUSD: dec("-2265.03"), ImpactARS: dec("-3990982.86"), DrawdownUSD: -0.2265, DrawdownARS: -0.2265},
			},
			Positions: []domain.PositionResult{
				{Symbol: "MYTECH", Resolution: domain.ResolvedFallback, ValueUSD: dec("1500"), ValueARS: dec("2643000"), LossShare: 0},
				{Symbol: "NVDA", Resolution: domain.ResolvedCatalog, ValueUSD: dec("2000"), ValueARS: dec("3524000"), LossShare: 1},
			},
			SPOF:        domain.SPOF{DominantFactor: domain.FactorUSTech, HHITicker: 0.17, HHIFactor: 0.71, FDI: 0.54, CollapsingSymbols: []string{"NVDA"}},
			Warnings:    []string{longWarning},
			Assumptions: []string{"Betas and shocks are calibrated assumptions, not predictions. This is a stress test, not investment advice."},
		},
		Antidote: &domain.AntidoteResult{
			Status: domain.StatusProposals,
			Proposals: []domain.Proposal{
				{
					Antidote: "GLD", SourceKind: domain.SourceCash, SourceSymbol: "CASH_USD",
					AmountUSD: dec("500"), AmountARS: dec("881000"), QuantityRequiresQuote: true, Partial: true,
					TargetScenarioID: "us_tech_crash", SideEffects: []string{"CCL jump (+25%): the change in your portfolio goes from +0.00% to -0.30%"},
					Matrix: []domain.MatrixRow{
						{ScenarioID: "us_tech_crash", DrawdownBefore: -0.2265, DrawdownAfter: -0.2150},
						{ScenarioID: "fx_jump_25", DrawdownBefore: 0, DrawdownAfter: -0.0030},
					},
				},
				{
					Antidote: "XLP", SourceKind: domain.SourcePosition, SourceSymbol: "NVDA",
					AmountUSD: dec("1200.5"), AmountARS: dec("2115000"), EstimatedQuantity: dec("12"),
					SellQuantity: dec("5"), SellPriceUsed: dec("200"),
					QuotePriceUsed: dec("99.5"), ResidualAmount: dec("6.5"), TargetScenarioID: "us_tech_crash",
				},
			},
		},
	}
}

func renderBoth(t *testing.T, data domain.ReportData) (terminal, html string) {
	t.Helper()
	term, err := RenderTerminal(data, TerminalOptions{})
	if err != nil {
		t.Fatalf("RenderTerminal() error = %v; want nil", err)
	}
	h, err := RenderHTML(data)
	if err != nil {
		t.Fatalf("RenderHTML() error = %v; want nil", err)
	}
	return term, string(h)
}

func mustContain(t *testing.T, where, text string, wants ...string) {
	t.Helper()
	for _, w := range wants {
		if !strings.Contains(text, w) {
			t.Errorf("%s does not contain %q", where, w)
		}
	}
}

// A partial hedge or a missing quote must never look like a complete hedge
// with zero units.
func TestReports_ShowTheLimitsOfAProposal(t *testing.T) {
	t.Parallel()

	term, html := renderBoth(t, reviewData())
	mustContain(t, "terminal", term,
		"Proposal #1: Buy GLD", "Proposal #2: Buy XLP",
		"needs a quote (only the amount is known)",
		"Sell:            5 units of NVDA at $200.00 per unit",
		"[PARTIAL]", "Quote used:      $99.50 per unit", "Left as cash:    $6.50", "12 units")
	// The partial notice wraps at 80 columns, so compare it without line breaks.
	mustContain(t, "terminal (unwrapped)", strings.Join(strings.Fields(term), " "), "In US tech sell-off (-18%), the change would be -21.50%.")
	mustContain(t, "html", html,
		"Proposal #1: Buy GLD", "Proposal #2: Buy XLP",
		"needs a quote (only the amount is known)",
		"5 units of NVDA at $200.00 per unit",
		"PARTIAL.", "In US tech sell-off (-18%), the change would be -21.50%.",
		"$99.50 per unit", "Left as cash", "$6.50", "12 units")
	// Only the position-funded proposal sells units, so there is exactly one sell line.
	if n := strings.Count(term, "Sell:"); n != 1 {
		t.Errorf("terminal has %d sell lines; want 1", n)
	}
	for where, text := range map[string]string{"terminal": term, "html": html} {
		if strings.Contains(text, "Proposal #0") {
			t.Errorf("%s numbers a proposal from 0; want it to start at 1", where)
		}
	}
}

func TestReports_FormatMoneyAndPercent(t *testing.T) {
	t.Parallel()

	term, html := renderBoth(t, reviewData())
	mustContain(t, "terminal", term, "-22.65%", "-$2,265.03", "$500.00 (ARS 881,000.00)")
	mustContain(t, "html", html, "-22.65%", "-$2,265.03", "-ARS 3,990,982.86", "ARS 4,405,000.00")
	if strings.Contains(html, "$-") {
		t.Error("html writes the sign after the dollar sign; want -$")
	}
}

// Worst scenario first, in both outputs, whatever the input order.
func TestReports_ScenarioOrder(t *testing.T) {
	t.Parallel()

	term, html := renderBoth(t, reviewData())
	for where, text := range map[string]string{"terminal": term, "html": html} {
		worst, best := strings.Index(text, "US tech sell-off"), strings.LastIndex(text, "CCL jump")
		if worst < 0 || best < 0 || worst > best {
			t.Errorf("%s lists the scenarios as worst at %d, best at %d; want the worst first", where, worst, best)
		}
	}
}

// The color must agree with the number: a worse drawdown is red, a warning
// outcome and an unknown asset are not shown as ok.
func TestRenderHTML_ColorsFollowTheData(t *testing.T) {
	t.Parallel()

	_, html := renderBoth(t, reviewData())
	mustContain(t, "html", html, `class="num delta-bad"`, `class="num delta-good"`, `badge badge-warn">Unknown: risk not measured`, `badge badge-ok">In our catalog`)

	noViable := reviewData()
	noViable.Antidote = &domain.AntidoteResult{Status: domain.StatusNoViableAntidote, Reason: "no candidate improves the worst scenario"}
	_, html = renderBoth(t, noViable)
	mustContain(t, "html", html, `badge badge-warn">No safe option found`)
}

func TestRenderHTML_Structure(t *testing.T) {
	t.Parallel()

	_, html := renderBoth(t, reviewData())
	mustContain(t, "html", html, "<header>", "<main>", "</main>", "<footer", "<h1>", "<h2 ", `<th scope="col"`)
	if strings.Contains(html, "<th>") {
		t.Error("html has a <th> without scope")
	}
}

// Text from outside must never become markup. NewPortfolio rejects such
// symbols already, and this is the second line of defense in the report.
func TestRenderHTML_EscapesHostileText(t *testing.T) {
	t.Parallel()

	hostile := `<script>alert(1)</script>`
	data := reviewData()
	data.Attack.Scenarios[0].Name = hostile
	data.Attack.Positions[0].Symbol = hostile
	data.Attack.Warnings = []string{hostile}
	data.Attack.Assumptions = []string{hostile}
	data.Attack.SPOF.CollapsingSymbols = []string{hostile}
	data.Antidote.Reason = hostile
	data.Antidote.Proposals[0].Antidote = hostile
	data.Antidote.Proposals[0].SideEffects = []string{hostile}
	_, html := renderBoth(t, data)
	if strings.Contains(html, "<script>alert") {
		t.Error("html contains an unescaped <script> tag from input text")
	}
	if !strings.Contains(html, "&lt;script&gt;alert(1)&lt;/script&gt;") {
		t.Error("html does not contain the escaped form of the input text")
	}
}

func TestRenderTerminal_FitsEightyColumns(t *testing.T) {
	t.Parallel()

	data := reviewData()
	data.Antidote.Reason = longWarning
	data.Antidote.Proposals[0].SideEffects = []string{longWarning}
	term, _ := renderBoth(t, data)
	for _, line := range strings.Split(term, "\n") {
		if n := utf8.RuneCountInString(line); n > 80 {
			t.Errorf("terminal line has %d columns: %q; want at most 80", n, line)
		}
	}
}

// On the chart, a bar never covers a label, and the hedge bar sits below the
// current bar instead of on top of it.
func TestBuildSVGRows_NothingOverlaps(t *testing.T) {
	t.Parallel()

	data := reviewData()
	scenarios := []domain.ScenarioResult{data.Attack.Scenarios[1], data.Attack.Scenarios[0]}
	rows, height := buildSVGRows(scenarios, data.Antidote)
	if len(rows) != 2 || !rows[0].HasAfter || !rows[1].HasAfter {
		t.Fatalf("buildSVGRows() = %d rows, with hedge %v/%v; want 2 rows with a hedge bar", len(rows), rows[0].HasAfter, rows[1].HasAfter)
	}
	for i, r := range rows {
		if r.AfterY < r.BeforeY+12 {
			t.Errorf("row %d hedge bar at y=%d overlaps the current bar at y=%d", i, r.AfterY, r.BeforeY)
		}
		if r.BeforeTextY == r.AfterTextY || r.LabelY >= r.BeforeY {
			t.Errorf("row %d texts are on the same line or touch the bars: label %d, now %d, hedge %d", i, r.LabelY, r.BeforeTextY, r.AfterTextY)
		}
		if r.BeforeX+r.BeforeWidth > r.BeforeTextX || r.AfterX+r.AfterWidth > r.AfterTextX {
			t.Errorf("row %d: a value label starts inside its bar", i)
		}
		if r.BeforeX < 0 || r.AfterX < 0 {
			t.Errorf("row %d: a bar starts at a negative x (%d, %d)", i, r.BeforeX, r.AfterX)
		}
	}
	if rows[len(rows)-1].AfterY+12 > height {
		t.Errorf("chart height %d cuts the last bar at y=%d", height, rows[len(rows)-1].AfterY+12)
	}
	// The worst drawdown gets the longest bar.
	if rows[0].BeforeWidth <= rows[1].BeforeWidth {
		t.Errorf("worst scenario bar is %d wide and the best one is %d; want the worst longer", rows[0].BeforeWidth, rows[1].BeforeWidth)
	}
}

// Bug it catches: scenario IDs such as us_tech_crash leaked into a report
// written for someone with no finance background. Names are shown instead.
func TestRenderHTML_ShowsNamesNotScenarioIDs(t *testing.T) {
	t.Parallel()
	_, html := renderBoth(t, reviewData())
	for _, id := range []string{"us_tech_crash", "fx_jump_25"} {
		if strings.Contains(html, id) {
			t.Errorf("html contains the scenario ID %q; want the scenario name", id)
		}
	}
	mustContain(t, "html", html,
		"Your portfolio would lose about 22.65% of its value, roughly $2,265.03.",
		"Protects you from", "US tech sell-off (-18%)")
}

// A proposal that asks for more money than the whole portfolio is worth must
// say so. Hand values: the two lines are worth 1500 and 500, so the portfolio
// is 2000, and a 5000 proposal is 2.5 times that.
func TestRenderHTML_SaysWhenAProposalIsBiggerThanThePortfolio(t *testing.T) {
	t.Parallel()
	data := reviewData()
	data.Attack.Positions = []domain.PositionResult{
		{Symbol: "NVDA", Resolution: domain.ResolvedCatalog, ValueUSD: dec("1500"), ValueARS: dec("2643000")},
		{Symbol: "CASH_USD", Resolution: domain.ResolvedCatalog, ValueUSD: dec("500"), ValueARS: dec("881000")},
	}
	data.Antidote.Proposals[0].AmountUSD = dec("5000")
	data.Antidote.Proposals[1].AmountUSD = dec("1200.5")
	_, html := renderBoth(t, data)
	mustContain(t, "html", html, "That is 2.5 times the value of your current portfolio ($2,000.00).")
	if n := strings.Count(html, "times the value of your current portfolio"); n != 1 {
		t.Errorf("html has %d size notes; want 1, only for the proposal above the portfolio value", n)
	}
}

// Bug it catches: internal codes with underscores (CASH_USD, US_TECH) showed
// in the report. The reader sees plain words in every visible text.
func TestRenderHTML_NoCodesWithUnderscoresInVisibleText(t *testing.T) {
	t.Parallel()
	data := reviewData()
	data.Attack.SPOF.FalseDiversification = true
	data.Attack.Positions = append(data.Attack.Positions, domain.PositionResult{Symbol: domain.SymbolCashUSD, Resolution: domain.ResolvedCatalog, ValueUSD: dec("500"), ValueARS: dec("881000")})
	_, html := renderBoth(t, data)
	body := html[strings.Index(html, "</style>"):]
	for _, code := range []string{"CASH_USD", "US_TECH"} {
		if strings.Contains(body, code) {
			t.Errorf("html shows the code %q; want it in plain words", code)
		}
	}
	mustContain(t, "html", body, "Cash in dollars", "US technology stocks")
}
