package report

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/shopspring/decimal"
	"github.com/tizianno/chaos-iol/internal/domain"
)

func sampleReportData() domain.ReportData {
	return domain.ReportData{
		Attack: domain.AttackResult{
			SchemaVersion:   "1",
			FXRateCCL:       decimal.RequireFromString("1762.00"),
			BaseCurrency:    domain.USD,
			WorstScenarioID: "us_tech_crash",
			Scenarios: []domain.ScenarioResult{
				{
					ID:          "us_tech_crash",
					Name:        "US tech sell-off (-18%)",
					ImpactUSD:   decimal.RequireFromString("-1800.00"),
					ImpactARS:   decimal.RequireFromString("-3171600.00"),
					DrawdownUSD: -0.18,
					DrawdownARS: -0.18,
				},
				{
					ID:          "global_stagflation",
					Name:        "Global stagflation",
					ImpactUSD:   decimal.RequireFromString("-1250.00"),
					ImpactARS:   decimal.RequireFromString("-2202500.00"),
					DrawdownUSD: -0.125,
					DrawdownARS: -0.125,
				},
				{
					ID:          "fx_jump_25",
					Name:        "CCL jump (+25%)",
					ImpactUSD:   decimal.RequireFromString("-200.00"),
					ImpactARS:   decimal.RequireFromString("-352400.00"),
					DrawdownUSD: -0.02,
					DrawdownARS: 0.225,
				},
			},
			Positions: []domain.PositionResult{
				{
					Symbol:     "NVDA",
					Resolution: domain.ResolvedCatalog,
					ValueUSD:   decimal.RequireFromString("2000.00"),
					ValueARS:   decimal.RequireFromString("3524000.00"),
					LossShare:  0.22,
				},
				{
					Symbol:     "AAPL",
					Resolution: domain.ResolvedCatalog,
					ValueUSD:   decimal.RequireFromString("1800.00"),
					ValueARS:   decimal.RequireFromString("3171600.00"),
					LossShare:  0.20,
				},
			},
			SPOF: domain.SPOF{
				DominantFactor:       domain.FactorUSTech,
				HHITicker:            0.174,
				HHIFactor:            0.825,
				FDI:                  4.74,
				FalseDiversification: true,
				CollapsingSymbols:    []string{"NVDA", "AAPL", "MSFT", "AMZN", "GOOGL", "META"},
			},
			Warnings:    []string{"1 asset resolved with heuristic classification"},
			Assumptions: []string{"Linear factor shock model with CCL translation"},
		},
		Antidote: &domain.AntidoteResult{
			SchemaVersion: "1",
			Status:        domain.StatusProposals,
			Proposals: []domain.Proposal{
				{
					Antidote:          "GLD",
					SourceKind:        domain.SourcePosition,
					SourceSymbol:      "NVDA",
					AmountUSD:         decimal.RequireFromString("1200.00"),
					AmountARS:         decimal.RequireFromString("2114400.00"),
					EstimatedQuantity: decimal.RequireFromString("5.5000"),
					TargetScenarioID:  "us_tech_crash",
					Matrix: []domain.MatrixRow{
						{
							ScenarioID:     "us_tech_crash",
							DrawdownBefore: -0.18,
							DrawdownAfter:  -0.075,
						},
						{
							ScenarioID:     "global_stagflation",
							DrawdownBefore: -0.125,
							DrawdownAfter:  -0.052,
						},
						{
							ScenarioID:     "fx_jump_25",
							DrawdownBefore: -0.02,
							DrawdownAfter:  -0.018,
						},
					},
					SideEffects: []string{"none"},
				},
			},
		},
	}
}

func TestRenderTerminal(t *testing.T) {
	data := sampleReportData()

	for _, color := range []bool{false, true} {
		t.Run(fmt.Sprintf("color=%v", color), func(t *testing.T) {
			out, err := RenderTerminal(data, TerminalOptions{Color: color})
			if err != nil {
				t.Fatalf("RenderTerminal(color=%v) failed: %v", color, err)
			}

			// Required labels
			if !strings.Contains(out, LevelCritical) {
				t.Errorf("output missing %q label", LevelCritical)
			}
			if !strings.Contains(out, LevelWarn) {
				t.Errorf("output missing %q label", LevelWarn)
			}
			if !strings.Contains(out, LevelOK) {
				t.Errorf("output missing %q label", LevelOK)
			}

			// Required content
			if !strings.Contains(out, "FALSE DIVERSIFICATION DETECTED") {
				t.Error("output missing false diversification alert")
			}
			if !strings.Contains(out, "us_tech_crash") {
				t.Error("output missing worst scenario ID")
			}
			if !strings.Contains(out, "GLD") {
				t.Error("output missing antidote proposal GLD")
			}
		})
	}
}

func TestRenderHTML(t *testing.T) {
	data := sampleReportData()

	htmlBytes1, err := RenderHTML(data)
	if err != nil {
		t.Fatalf("RenderHTML() failed: %v", err)
	}

	htmlBytes2, err := RenderHTML(data)
	if err != nil {
		t.Fatalf("RenderHTML() second run failed: %v", err)
	}

	// Determinism check
	if !bytes.Equal(htmlBytes1, htmlBytes2) {
		t.Fatal("RenderHTML is not deterministic: two calls produced different output")
	}

	htmlStr := string(htmlBytes1)

	// Security & format checks: no scripts, no external stylesheets/scripts
	if strings.Contains(strings.ToLower(htmlStr), "<script") {
		t.Error("HTML report must not contain <script> tags")
	}
	if strings.Contains(htmlStr, "src=") || strings.Contains(htmlStr, "@import") || strings.Contains(htmlStr, "<link") {
		t.Error("HTML report must not contain external assets or links")
	}

	// Structure checks
	if !strings.Contains(htmlStr, "<!DOCTYPE html>") {
		t.Error("HTML report missing <!DOCTYPE html>")
	}
	if !strings.Contains(htmlStr, "<svg") {
		t.Error("HTML report missing <svg> chart")
	}
	if !strings.Contains(htmlStr, "<title>") {
		t.Error("HTML report missing <title>")
	}
	if !strings.Contains(htmlStr, "<desc>") {
		t.Error("HTML report missing SVG <desc>")
	}
	if !strings.Contains(htmlStr, "less diversified than they look") {
		t.Error("HTML report missing false diversification alert")
	}
	if !strings.Contains(htmlStr, "GLD") {
		t.Error("HTML report missing GLD antidote")
	}

	// Size check: should be around 10-40 KB, definitely under 60 KB limit
	if len(htmlBytes1) > 60000 {
		t.Errorf("HTML size (%d bytes) exceeds 60,000 bytes limit", len(htmlBytes1))
	}
}

// The hedge section always says that its proposals are simulations, whatever the
// status, and a report with no hedge section does not carry the notice.
// Bug it catches: a proposal read as an order.
func TestRenderTerminal_HedgeNotice(t *testing.T) {
	t.Parallel()
	const first, last = "Proposals are simulations, not orders and not financial advice", "placed through IOL's MCP"
	oneLine := func(s string) string { return strings.Join(strings.Fields(s), " ") }
	for name, data := range map[string]domain.ReportData{"review": reviewData(), "no hedge needed": noHedgeData(), "alert": alertData()} {
		out := oneLine(render(t, data, TerminalOptions{}))
		if !strings.Contains(out, first) || !strings.Contains(out, last) {
			t.Errorf("%s: the hedge section has no notice that proposals are simulations", name)
		}
	}
	data := reviewData()
	data.Antidote = nil
	if out := oneLine(render(t, data, TerminalOptions{})); strings.Contains(out, first) {
		t.Error("a report with no hedge section carries the hedge notice")
	}
}
