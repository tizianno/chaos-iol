package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/shopspring/decimal"

	"github.com/tizianno/chaos-iol/internal/domain"
)

// maxInlineReportBytes is the ceiling for returning a report body over HTTP.
// Above it the tool returns the summary only.
const maxInlineReportBytes = 60000

// Report delivery values in the generate_chaos_report output.
const (
	deliveryFile    = "file"
	deliveryInline  = "inline"
	deliveryOmitted = "omitted_too_large"
)

// The four tools. The descriptions are product copy: a host reads them to
// learn the units, the order of calls, and the confirmation rule.
var (
	toolListScenarios = toolDef{
		name: "list_chaos_scenarios",
		desc: "List the stress scenarios this engine can run, with the shock applied to each risk factor. " +
			"Shocks are fractions: -0.08 means -8%. Use the ids with run_chaos_attack; without scenario_ids that tool runs all of them. " +
			"Shocks are calibrated assumptions for a stress test, not predictions.",
	}
	toolRunAttack = toolDef{
		name: "run_chaos_attack",
		desc: "Use this whenever the user asks how risky, diversified or protected their investment portfolio is, or what could go wrong with it, even in a vague way and without naming chaos-iol. " +
			"Stress-test a portfolio under macro scenarios for Argentina and the US. Returns the impact and drawdown per scenario, " +
			"the worst scenario, the loss attribution per position, and the false-diversification diagnosis (several tickers that depend on one risk factor). " +
			"Call this before find_antidote or generate_chaos_report. " +
			"Units: every amount is a decimal string with an explicit currency; ratios and shocks are fractions, so -0.08 means -8%. " +
			"fx_rate_ccl is ARS per USD and must come from IOL's MCP or from the user; never estimate it or take it from a web page. " +
			"Map an IOL portfolio like this: call get_portfolio with currency=USD_CCL; each holding becomes one positions[] entry with market_value from its valuation, " +
			"quantity in units rather than lots, and currency USD when the valuation is in dollars (MEP or cable) or ARS when it is in pesos. " +
			"Normalize each symbol: strip -CI, -24H, -48H and .BA, and keep the D and C species. " +
			"Take settled cash from get_balance at T0: arg_ars becomes cash_ars; arg_usd plus eeuu_usd becomes cash_usd; never put CASH_ARS or CASH_USD inside positions. " +
			"Use the cable-dollar exchange rate that IOL's portfolio reports as fx_rate_ccl; it is already ARS per USD, so pass it unchanged. " +
			"If that rate is missing, ask the user for the CCL rate. " +
			"Do not put held symbols or balances in any other field. This is a stress test, not investment advice.",
	}
	toolFindAntidote = toolDef{
		name: "find_antidote",
		desc: "Search for the smallest hedge that improves the worst scenario without pushing another scenario below the current drawdown minus 0.005. " +
			"Returns status PROPOSALS, NO_HEDGE_NEEDED or NO_VIABLE_ANTIDOTE; none of them is an error, and no weak proposal is invented to fill the list. " +
			"Call run_chaos_attack first so you can show the Before vs After table. " +
			"It returns proposals, never orders: chaos-iol cannot place, modify or cancel an order and holds no IOL credentials. " +
			"Show the matrix (drawdown before vs after for every scenario), the warnings and the side effects to the user, then place an order through IOL's MCP only after the user explicitly confirms. " +
			"Units: amounts are decimal strings with an explicit currency; ratios and shocks are fractions, so -0.08 means -8%. " +
			"quotes[].price is the price of one unit in the same scale as quantity. IOL's get_asset_quote returns lot_price per units_per_lot (usually 100) and unit_price; " +
			"send unit_price, or divide lot_price by units_per_lot, and keep the price currency explicit. " +
			"fx_rate_ccl is ARS per USD and must come from IOL's MCP or from the user; never estimate it. " +
			"This is a stress test, not investment advice.",
	}
	toolGenerateReport = toolDef{
		name: "generate_chaos_report",
		desc: "Recompute run_chaos_attack and find_antidote for the portfolio and return a self-contained HTML report plus a short executive summary. " +
			"It always recomputes from the portfolio and never trusts results supplied by the caller. " +
			"On a local stdio server it writes the HTML inside the report directory and returns path; output_path is required and force overwrites an existing file. " +
			"On the hosted HTTP server it opens no file and returns the HTML inline instead; output_path and force are rejected there and a report above 60000 bytes is returned as the summary only with delivery omitted_too_large. " +
			"The tool cannot open or display anything: when delivery is inline, present the full HTML to the user as an HTML file or artifact they can open, and do not only summarize it. " +
			"When delivery is omitted_too_large, tell the user the report was too large to return and give the executive summary. " +
			"When delivery is file, tell the user the path is on the machine that runs the server. " +
			"mode is required and is CASH_INJECTION or ZERO_CASH_SWAP. " +
			"Units are the same as the other tools: amounts are decimal strings with an explicit currency, ratios are fractions (-0.08 is -8%), and fx_rate_ccl is ARS per USD from IOL or the user. " +
			"This is a stress test, not investment advice.",
	}
)

// portfolioFields is the wire form of a portfolio, flattened into the schema
// of each tool that takes one.
type portfolioFields struct {
	Positions []domain.Position `json:"positions" jsonschema:"holdings of the account; each market_value is in that position's currency"`
	CashARS   decimal.Decimal   `json:"cash_ars,omitempty" jsonschema:"settled cash in ARS as a decimal string; omit or \"0\" when there is none"`
	CashUSD   decimal.Decimal   `json:"cash_usd,omitempty" jsonschema:"settled cash in USD as a decimal string; omit or \"0\" when there is none"`
	FXRateCCL decimal.Decimal   `json:"fx_rate_ccl" jsonschema:"CCL rate in ARS per USD as a decimal string; required and greater than zero"`
}

// raw returns the untrusted portfolio form domain validates.
func (p portfolioFields) raw() domain.RawPortfolio {
	return domain.RawPortfolio{
		Positions: p.Positions,
		CashARS:   p.CashARS,
		CashUSD:   p.CashUSD,
		FXRateCCL: p.FXRateCCL,
	}
}

// attackInput is the input of run_chaos_attack.
type attackInput struct {
	portfolioFields
	ScenarioIDs  []string        `json:"scenario_ids,omitempty" jsonschema:"scenario ids from list_chaos_scenarios; omit to run every scenario"`
	BaseCurrency domain.Currency `json:"base_currency,omitempty" jsonschema:"only USD is supported; omit for USD"`
}

// hedgeInput is the input shared by find_antidote and generate_chaos_report.
type hedgeInput struct {
	portfolioFields
	Mode              domain.Mode      `json:"mode" jsonschema:"CASH_INJECTION adds new money; ZERO_CASH_SWAP moves existing value using idle cash first and then the largest losing positions"`
	TargetMaxDrawdown float64          `json:"target_max_drawdown,omitempty" jsonschema:"fraction between -1 and 0 that the worst scenario must reach; defaults to -0.08 for -8 percent"`
	MaxBudgetUSD      *decimal.Decimal `json:"max_budget_usd,omitempty" jsonschema:"spending cap in USD as a decimal string; omit or null for no cap; \"0\" means nothing to spend"`
	Quotes            []domain.Quote   `json:"quotes,omitempty" jsonschema:"prices used to round quantities; price is per one unit in the same scale as quantity"`
	BaseCurrency      domain.Currency  `json:"base_currency,omitempty" jsonschema:"only USD is supported; omit for USD"`
}

// antidoteInput is the input of find_antidote.
type antidoteInput struct {
	hedgeInput
}

// reportInput is the input of generate_chaos_report.
type reportInput struct {
	hedgeInput
	OutputPath string `json:"output_path,omitempty" jsonschema:"file name for the HTML report on the stdio server; required there and rejected on HTTP"`
	Force      bool   `json:"force,omitempty" jsonschema:"overwrite an existing report file on the stdio server; rejected on HTTP"`
}

// scenariosOut is the output of list_chaos_scenarios.
type scenariosOut struct {
	SchemaVersion string            `json:"schema_version"`
	Scenarios     []domain.Scenario `json:"scenarios"`
}

// reportOut is the output of generate_chaos_report.
type reportOut struct {
	SchemaVersion    string `json:"schema_version"`
	ExecutiveSummary string `json:"executive_summary"`
	Delivery         string `json:"delivery"`
	Path             string `json:"path,omitempty"`
	HTML             string `json:"html,omitempty"`
	HTMLBytes        int    `json:"html_bytes,omitempty"`
}

// listScenarios returns the scenarios in catalog order.
func (s *Server) listScenarios(_ context.Context, _ struct{}) (*mcp.CallToolResult, error) {
	if s.deps.Scenarios == nil {
		return nil, errors.New("scenario lister is not configured")
	}
	scenarios := s.deps.Scenarios.Scenarios()
	if scenarios == nil {
		scenarios = []domain.Scenario{}
	}
	return jsonResult(scenariosOut{SchemaVersion: domain.SchemaVersion, Scenarios: scenarios})
}

// runAttack validates the portfolio and the request, then runs the scenarios.
func (s *Server) runAttack(ctx context.Context, in attackInput) (*mcp.CallToolResult, error) {
	if s.deps.Attacker == nil {
		return nil, errors.New("attacker is not configured")
	}
	p, err := domain.NewPortfolio(in.raw())
	if err != nil {
		return nil, err
	}
	req, err := domain.NewAttackRequest(domain.AttackRequest{
		ScenarioIDs:  in.ScenarioIDs,
		BaseCurrency: in.BaseCurrency,
	})
	if err != nil {
		return nil, err
	}
	res, err := s.deps.Attacker.Run(ctx, p, req)
	if err != nil {
		return nil, err
	}
	return jsonResult(res)
}

// findAntidote validates the portfolio and the request, then searches for a
// hedge. It never places an order.
func (s *Server) findAntidote(ctx context.Context, in antidoteInput) (*mcp.CallToolResult, error) {
	if s.deps.Finder == nil {
		return nil, errors.New("optimizer is not configured")
	}
	p, err := domain.NewPortfolio(in.raw())
	if err != nil {
		return nil, err
	}
	req, err := domain.NewAntidoteRequest(domain.AntidoteRequest{
		BaseCurrency:      in.BaseCurrency,
		Mode:              in.Mode,
		TargetMaxDrawdown: in.TargetMaxDrawdown,
		MaxBudgetUSD:      in.MaxBudgetUSD,
		Quotes:            in.Quotes,
	})
	if err != nil {
		return nil, err
	}
	res, err := s.deps.Finder.Find(ctx, p, req)
	if err != nil {
		return nil, err
	}
	return jsonResult(res)
}

// checkReportDelivery enforces the two delivery modes before any work runs:
// HTTP returns the HTML inline and takes no path, while stdio writes a file and
// needs one.
func checkReportDelivery(httpDelivery bool, outputPath string, force bool) error {
	if httpDelivery {
		if outputPath != "" {
			return &domain.FieldError{Field: "output_path", Value: outputPath,
				Reason: "is not accepted over HTTP; the report is returned inline"}
		}
		if force {
			return &domain.FieldError{Field: "force", Value: "true",
				Reason: "is not accepted over HTTP; the report is returned inline"}
		}
		return nil
	}
	if outputPath == "" {
		return &domain.FieldError{Field: "output_path", Value: "",
			Reason: "is required over stdio; give a file name for the HTML report"}
	}
	return nil
}

// generateReport recomputes both results from the portfolio. The delivery mode
// is fixed by cmd when it builds the server.
func (s *Server) generateReport(ctx context.Context, in reportInput) (*mcp.CallToolResult, error) {
	if s.deps.Attacker == nil || s.deps.Finder == nil || s.deps.Reports == nil {
		return nil, errors.New("report dependencies are not configured")
	}
	httpDelivery := s.deps.Delivery == DeliveryHTTP
	if err := checkReportDelivery(httpDelivery, in.OutputPath, in.Force); err != nil {
		return nil, err
	}
	p, err := domain.NewPortfolio(in.raw())
	if err != nil {
		return nil, err
	}
	attackReq, err := domain.NewAttackRequest(domain.AttackRequest{BaseCurrency: in.BaseCurrency})
	if err != nil {
		return nil, err
	}
	attack, err := s.deps.Attacker.Run(ctx, p, attackReq)
	if err != nil {
		return nil, err
	}
	antidoteReq, err := domain.NewAntidoteRequest(domain.AntidoteRequest{
		BaseCurrency:      in.BaseCurrency,
		Mode:              in.Mode,
		TargetMaxDrawdown: in.TargetMaxDrawdown,
		MaxBudgetUSD:      in.MaxBudgetUSD,
		Quotes:            in.Quotes,
	})
	if err != nil {
		return nil, err
	}
	antidote, err := s.deps.Finder.Find(ctx, p, antidoteReq)
	if err != nil {
		return nil, err
	}
	data := domain.ReportData{Attack: attack, Antidote: &antidote}
	summary := executiveSummary(data)

	if httpDelivery {
		html, rerr := s.deps.Reports.RenderHTML(data)
		if rerr != nil {
			return nil, rerr
		}
		out := reportOut{SchemaVersion: domain.SchemaVersion, ExecutiveSummary: summary, Delivery: deliveryInline}
		if len(html) > maxInlineReportBytes {
			out.Delivery = deliveryOmitted
			out.HTMLBytes = len(html)
			return jsonResult(out)
		}
		out.HTML = string(html)
		return jsonResult(out)
	}

	path, err := s.deps.Reports.WriteReport(data, in.OutputPath, in.Force)
	if err != nil {
		return nil, err
	}
	return jsonResult(reportOut{
		SchemaVersion:    domain.SchemaVersion,
		ExecutiveSummary: summary,
		Delivery:         deliveryFile,
		Path:             path,
	})
}

// executiveSummary is deterministic text built from the computed numbers so a
// host never has to do the arithmetic.
func executiveSummary(data domain.ReportData) string {
	var b strings.Builder
	a := data.Attack
	worstName := a.WorstScenarioID
	drawdown := 0.0
	for _, sc := range a.Scenarios {
		if sc.ID == a.WorstScenarioID {
			worstName = sc.Name
			drawdown = sc.DrawdownUSD
			break
		}
	}
	fmt.Fprintf(&b, "Worst scenario: %s (%s) with a %.2f%% drawdown in USD.", a.WorstScenarioID, worstName, drawdown*100)
	if a.SPOF.FalseDiversification {
		fmt.Fprintf(&b, " False diversification detected: %d symbols collapse together on %s (FDI %.2f).",
			len(a.SPOF.CollapsingSymbols), a.SPOF.DominantFactor, a.SPOF.FDI)
	} else {
		fmt.Fprintf(&b, " No false diversification detected (FDI %.2f).", a.SPOF.FDI)
	}
	if data.Antidote == nil {
		b.WriteString(" No hedge search was run.")
	} else {
		writeHedgeSummary(&b, *data.Antidote)
	}
	b.WriteString(" Stress test with calibrated assumptions, not investment advice.")
	return b.String()
}

// writeHedgeSummary adds the outcome of the hedge search.
func writeHedgeSummary(b *strings.Builder, a domain.AntidoteResult) {
	switch a.Status {
	case domain.StatusProposals:
		if len(a.Proposals) == 0 {
			b.WriteString(" Hedge search: proposals reported without detail.")
			return
		}
		p := a.Proposals[0]
		fmt.Fprintf(b, " Best proposal: %s for %s USD", p.Antidote, p.AmountUSD.String())
		before, after := targetDrawdowns(p)
		fmt.Fprintf(b, "; %s goes from %.2f%% to %.2f%%.", p.TargetScenarioID, before*100, after*100)
	case domain.StatusNoHedgeNeeded:
		fmt.Fprintf(b, " No hedge needed: %s", a.Reason)
	case domain.StatusNoViableAntidote:
		fmt.Fprintf(b, " No viable antidote: %s", a.Reason)
	default:
		fmt.Fprintf(b, " Hedge search status: %s.", a.Status)
	}
}

// targetDrawdowns returns the before and after drawdown of the proposal's
// target scenario.
func targetDrawdowns(p domain.Proposal) (before, after float64) {
	for _, row := range p.Matrix {
		if row.ScenarioID == p.TargetScenarioID {
			return row.DrawdownBefore, row.DrawdownAfter
		}
	}
	return 0, 0
}
