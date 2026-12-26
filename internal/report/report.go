// Package report renders attack and antidote results as terminal text or a
// self-contained HTML file, and writes that file inside a confined directory.
package report

import (
	"bytes"
	"fmt"
	"html/template"
	"math"
	"sort"
	"strings"

	"github.com/shopspring/decimal"

	"github.com/tizianno/chaos-iol/internal/domain"
)

// termWidth is the widest line the terminal report writes.
const termWidth = 80

// Level labels for terminal and HTML.
const (
	LevelCritical = "CRITICAL"
	LevelWarn     = "WARN"
	LevelOK       = "OK"
)

// ANSI color codes.
const (
	ansiReset  = "\033[0m"
	ansiBold   = "\033[1m"
	ansiRed    = "\033[31m"
	ansiYellow = "\033[33m"
	ansiGreen  = "\033[32m"
	ansiCyan   = "\033[36m"
	ansiGray   = "\033[90m"
)

func levelForDrawdown(dd float64) string {
	switch {
	case dd <= -0.15:
		return LevelCritical
	case dd <= -0.05:
		return LevelWarn
	default:
		return LevelOK
	}
}

func colorize(text, color string, enable bool) string {
	if !enable {
		return text
	}
	return color + text + ansiReset
}

func formatPercent(v float64) string {
	return fmt.Sprintf("%+.2f%%", v*100)
}

func formatPercentRaw(v float64) string {
	return fmt.Sprintf("%.2f%%", v*100)
}

// hedgeNotice is printed above the hedge proposals of the terminal report. A
// proposal is a simulation: nothing is bought or sold here.
const hedgeNotice = "Proposals are simulations, not orders and not financial advice. Nothing is bought or sold here: any order is confirmed with you and placed through IOL's MCP."

// TerminalOptions are the choices the caller makes about the terminal. The
// renderer reads no environment, so the same data and options always give the
// same text; the caller decides from the terminal and the environment.
type TerminalOptions struct {
	// Color adds ANSI colors. Every level also has a text label, and every bar
	// has a signed number next to it, so nothing depends on color alone.
	Color bool
	// ASCII draws the bars with # and + instead of block characters.
	ASCII bool
}

// RenderTerminal renders the terminal report. Output is deterministic.
func RenderTerminal(data domain.ReportData, opts TerminalOptions) (string, error) {
	color := opts.Color
	style := barStyleFor(opts.ASCII)
	var b strings.Builder

	// Header
	b.WriteString(colorize("================================================================================", ansiCyan, color))
	b.WriteString("\n")
	b.WriteString(colorize(" CHAOS-IOL: PORTFOLIO FINANCIAL STRESS TEST REPORT", ansiBold+ansiCyan, color))
	b.WriteString("\n")
	b.WriteString(colorize("================================================================================", ansiCyan, color))
	b.WriteString("\n")

	fxStr := data.Attack.FXRateCCL.StringFixed(2)
	baseCurr := string(data.Attack.BaseCurrency)
	if baseCurr == "" {
		baseCurr = "USD"
	}
	b.WriteString(fmt.Sprintf("FX CCL Rate: %s ARS/USD | Base Currency: %s | Schema: v%s\n", fxStr, baseCurr, data.Attack.SchemaVersion))

	// Find worst scenario
	var worst domain.ScenarioResult
	hasWorst := false
	for _, s := range data.Attack.Scenarios {
		if s.ID == data.Attack.WorstScenarioID {
			worst = s
			hasWorst = true
			break
		}
	}
	if !hasWorst && len(data.Attack.Scenarios) > 0 {
		worst = data.Attack.Scenarios[0]
		hasWorst = true
	}

	if hasWorst {
		lvl := levelForDrawdown(worst.DrawdownUSD)
		colorCode := ansiGreen
		if lvl == LevelCritical {
			colorCode = ansiRed
		} else if lvl == LevelWarn {
			colorCode = ansiYellow
		}
		b.WriteString(fmt.Sprintf("Worst Scenario: %s\n",
			colorize(fmt.Sprintf("[%s] %s (%s)", lvl, truncate(worst.Name, 40), worst.ID), colorCode+ansiBold, color),
		))
		b.WriteString(fmt.Sprintf("  Drawdown: %s | Impact: %s\n", formatPercent(worst.DrawdownUSD), formatUSD(worst.ImpactUSD)))
	}
	b.WriteString("\n")

	// SPOF & False Diversification Block
	spof := data.Attack.SPOF
	b.WriteString(colorize("--------------------------------------------------------------------------------", ansiGray, color))
	b.WriteString("\n")
	b.WriteString(colorize(" CONCENTRATION & FALSE DIVERSIFICATION DIAGNOSIS", ansiBold, color))
	b.WriteString("\n")
	b.WriteString(colorize("--------------------------------------------------------------------------------", ansiGray, color))
	b.WriteString("\n")

	b.WriteString(fmt.Sprintf("Dominant Risk Factor: %s\n", spof.DominantFactor))
	b.WriteString(fmt.Sprintf("Ticker HHI:           %.4f\n", spof.HHITicker))
	b.WriteString(fmt.Sprintf("Factor HHI:           %.4f\n", spof.HHIFactor))
	b.WriteString(fmt.Sprintf("FDI Ratio:            %.4f\n", spof.FDI))

	if spof.FalseDiversification {
		b.WriteString(colorize(fmt.Sprintf("[CRITICAL] FALSE DIVERSIFICATION DETECTED: FDI %.2f\n", spof.FDI), ansiRed+ansiBold, color))
		if len(spof.CollapsingSymbols) > 0 {
			b.WriteString(fmt.Sprintf("  Collapsing Assets (%d): %s\n", len(spof.CollapsingSymbols), strings.Join(spof.CollapsingSymbols, ", ")))
		}
	} else {
		b.WriteString(colorize("[OK] No false diversification detected.\n", ansiGreen, color))
	}
	b.WriteString("\n")

	// Scenarios breakdown (sorted worst to best: most negative DrawdownUSD first)
	scenarios := append([]domain.ScenarioResult(nil), data.Attack.Scenarios...)
	sort.SliceStable(scenarios, func(i, j int) bool {
		if scenarios[i].DrawdownUSD != scenarios[j].DrawdownUSD {
			return scenarios[i].DrawdownUSD < scenarios[j].DrawdownUSD
		}
		return scenarios[i].ID < scenarios[j].ID
	})

	b.WriteString(colorize("--------------------------------------------------------------------------------", ansiGray, color))
	b.WriteString("\n")
	b.WriteString(colorize(" MACRO SCENARIOS STRESS TEST (Worst to Best)", ansiBold, color))
	b.WriteString("\n")
	b.WriteString(colorize("--------------------------------------------------------------------------------", ansiGray, color))
	b.WriteString("\n")
	b.WriteString(fmt.Sprintf("%-10s %-29s %-*s %8s %16s\n", "LEVEL", "SCENARIO", barWidth, "BAR", "DRAWDOWN", "IMPACT USD"))
	b.WriteString(fmt.Sprintf("%-10s %-29s %-*s %8s %16s\n", "-----", "--------", barWidth, "---", "--------", "----------"))

	// A full bar is the largest move in the table, and the legend says how much.
	var largest float64
	for _, s := range scenarios {
		largest = math.Max(largest, math.Abs(s.DrawdownUSD))
	}
	for _, s := range scenarios {
		lvl := levelForDrawdown(s.DrawdownUSD)
		colorCode := ansiGreen
		if lvl == LevelCritical {
			colorCode = ansiRed
		} else if lvl == LevelWarn {
			colorCode = ansiYellow
		}
		// Pad before coloring: the escape codes would count as width.
		b.WriteString(fmt.Sprintf("%s %-29s %s %8s %16s\n",
			colorize(fmt.Sprintf("%-10s", "["+lvl+"]"), colorCode, color),
			truncate(s.Name, 29),
			colorize(textBar(s.DrawdownUSD, largest, style), colorCode, color),
			formatPercent(s.DrawdownUSD),
			formatUSD(s.ImpactUSD),
		))
	}
	if largest > 0 {
		b.WriteString(barLegend(style, largest))
		b.WriteString("\n")
	}
	b.WriteString("\n")

	// Antidote Section (if present)
	if data.Antidote != nil {
		b.WriteString(colorize("--------------------------------------------------------------------------------", ansiGray, color))
		b.WriteString("\n")
		b.WriteString(colorize(" HEDGE PROPOSALS (ANTIDOTE)", ansiBold, color))
		b.WriteString("\n")
		b.WriteString(colorize("--------------------------------------------------------------------------------", ansiGray, color))
		b.WriteString("\n")

		writeLines(&b, wrapLines("Notice: ", "        ", hedgeNotice, termWidth))
		b.WriteString(fmt.Sprintf("Status: %s\n", data.Antidote.Status))
		if data.Antidote.Reason != "" {
			writeLines(&b, wrapLines("Note:   ", "        ", data.Antidote.Reason, termWidth))
		}
		for i, prop := range data.Antidote.Proposals {
			title := fmt.Sprintf("Proposal #%d: Buy %s via %s", i+1, prop.Antidote, prop.SourceKind)
			if prop.SourceSymbol != "" {
				title += fmt.Sprintf(" (Source: %s)", prop.SourceSymbol)
			}
			b.WriteString("\n")
			writeLines(&b, wrapLines("", "  ", title, termWidth))
			b.WriteString(fmt.Sprintf("  Amount:          %s (%s)\n", formatUSD(prop.AmountUSD), formatARS(prop.AmountARS)))
			if prop.SellQuantity.IsPositive() {
				b.WriteString(fmt.Sprintf("  Sell:            %s\n", sellText(prop)))
			}
			b.WriteString(fmt.Sprintf("  Quantity:        %s\n", quantityText(prop)))
			if !prop.QuotePriceUsed.IsZero() {
				b.WriteString(fmt.Sprintf("  Quote used:      %s per unit\n", formatUSD(prop.QuotePriceUsed)))
			}
			if !prop.ResidualAmount.IsZero() {
				b.WriteString(fmt.Sprintf("  Left as cash:    %s\n", formatUSD(prop.ResidualAmount)))
			}
			b.WriteString(fmt.Sprintf("  Target scenario: %s\n", prop.TargetScenarioID))
			if prop.Partial {
				writeLines(&b, wrapLines("  [PARTIAL] ", "            ", partialText(prop, scenarioNames(data.Attack.Scenarios)), termWidth))
			}
			if len(prop.SideEffects) > 0 {
				writeLines(&b, wrapLines("  Side effects: ", "                ", strings.Join(prop.SideEffects, "; "), termWidth))
			}
			if len(prop.Matrix) > 0 {
				b.WriteString("  Before vs After Drawdowns:\n")
				b.WriteString(fmt.Sprintf("    %-24s %12s %12s %12s\n", "SCENARIO", "BEFORE", "AFTER", "DELTA"))
				b.WriteString(fmt.Sprintf("    %-24s %12s %12s %12s\n", "--------", "------", "-----", "-----"))
				for _, row := range prop.Matrix {
					delta := row.DrawdownAfter - row.DrawdownBefore
					deltaColor := ansiGreen
					if delta < 0 {
						deltaColor = ansiRed
					}
					b.WriteString(fmt.Sprintf("    %-24s %12s %12s %s\n",
						truncate(row.ScenarioID, 24),
						formatPercent(row.DrawdownBefore),
						formatPercent(row.DrawdownAfter),
						colorize(fmt.Sprintf("%12s", formatPercent(delta)), deltaColor, color),
					))
				}
			}
		}
		b.WriteString("\n")
	}
	// Positions Attribution (if present)
	if len(data.Attack.Positions) > 0 {
		b.WriteString(colorize("--------------------------------------------------------------------------------", ansiGray, color))
		b.WriteString("\n")
		b.WriteString(colorize(" PORTFOLIO POSITIONS & LOSS ATTRIBUTION", ansiBold, color))
		b.WriteString("\n")
		b.WriteString(colorize("--------------------------------------------------------------------------------", ansiGray, color))
		b.WriteString("\n")
		b.WriteString(fmt.Sprintf("%-12s %-12s %16s %12s %s\n", "SYMBOL", "RESOLUTION", "VALUE USD", "LOSS SHARE", "BAR"))
		b.WriteString(fmt.Sprintf("%-12s %-12s %16s %12s %s\n", "------", "----------", "---------", "----------", "---"))
		for _, pos := range data.Attack.Positions {
			// The loss share is a fraction of the whole loss, so the scale is fixed.
			line := fmt.Sprintf("%-12s %-12s %16s %12s %s",
				pos.Symbol,
				pos.Resolution,
				pos.ValueUSD.StringFixed(2),
				formatPercentRaw(pos.LossShare),
				textBar(-pos.LossShare, 1, style),
			)
			b.WriteString(strings.TrimRight(line, " "))
			b.WriteString("\n")
		}
		b.WriteString("Bars: " + style.loss + " is a loss; a full bar is 100% of the loss.\n")
		b.WriteString("\n")
	}

	// Warnings & Assumptions
	if len(data.Attack.Warnings) > 0 || len(data.Attack.Assumptions) > 0 {
		b.WriteString(colorize("--------------------------------------------------------------------------------", ansiGray, color))
		b.WriteString("\n")
		b.WriteString(colorize(" WARNINGS & ASSUMPTIONS", ansiBold, color))
		b.WriteString("\n")
		b.WriteString(colorize("--------------------------------------------------------------------------------", ansiGray, color))
		b.WriteString("\n")
		for _, w := range data.Attack.Warnings {
			writeLines(&b, wrapLines("  [WARN] ", "         ", w, termWidth))
		}
		for _, a := range data.Attack.Assumptions {
			writeLines(&b, wrapLines("  - ", "    ", a, termWidth))
		}
		b.WriteString("\n")
	}

	// Disclaimer
	b.WriteString(colorize("--------------------------------------------------------------------------------", ansiGray, color))
	b.WriteString("\n")
	b.WriteString(" NOTICE: Stress test based on macro assumptions, not investment advice.\n")
	b.WriteString(" Betas and shocks are reference calibrations, not predictions of future returns.\n")
	b.WriteString(colorize("================================================================================", ansiCyan, color))
	b.WriteString("\n")

	return b.String(), nil
}

type svgBarRow struct {
	ScenarioName string
	LabelY       int
	BeforeY      int
	BeforeX      int
	BeforeWidth  int
	BeforeColor  string
	BeforeText   string
	BeforeTextX  int
	BeforeTextY  int
	HasAfter     bool
	AfterY       int
	AfterX       int
	AfterWidth   int
	AfterColor   string
	AfterText    string
	AfterTextX   int
	AfterTextY   int
}

type htmlViewData struct {
	Title             string
	FXRateCCL         string
	BaseCurrency      string
	WorstScenarioName string
	WorstScenarioID   string
	WorstDrawdownStr  string
	WorstImpactUSD    string
	WorstLevel        string
	WorstLevelColor   string
	SPOF              domain.SPOF
	Scenarios         []domain.ScenarioResult
	Positions         []domain.PositionResult
	Antidote          *domain.AntidoteResult
	Warnings          []string
	Assumptions       []string
	SVGRows           []svgBarRow
	SVGHeight         int
	SVGWidth          int
	AxisX             int
	AxisTop           int
	WorstSentence     string
	PortfolioUSD      decimal.Decimal
	Names             map[string]string
}

var htmlTmpl = template.Must(template.New("report").Funcs(template.FuncMap{
	"formatPercent": func(v float64) string {
		return fmt.Sprintf("%+.2f%%", v*100)
	},
	"formatPercentRaw": func(v float64) string {
		return fmt.Sprintf("%.2f%%", v*100)
	},
	"level": levelForDrawdown,
	"levelClass": func(dd float64) string {
		switch {
		case dd <= -0.15:
			return "badge-critical"
		case dd <= -0.05:
			return "badge-warn"
		default:
			return "badge-ok"
		}
	},
	"delta": func(after, before float64) float64 {
		return after - before
	},
	"inc":             func(i int) int { return i + 1 },
	"usd":             formatUSD,
	"ars":             formatARS,
	"deltaClass":      deltaClass,
	"statusClass":     statusClass,
	"resolutionClass": resolutionClass,
	"quantityText":    quantityText,
	"sellText":        sellText,
	"partialText":     partialText,
	"quoteText":       func(p domain.Proposal) string { return formatUSD(p.QuotePriceUsed) + " per unit" },
	"scenarioLabel":   scenarioLabel,
	"factorText":      factorText,
	"statusText":      statusText,
	"resolutionText":  resolutionText,
	"sourceText":      sourceText,
	"assetLabel":      assetLabel,
	"sizeNote":        sizeNote,
}).Parse(`<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1.0">
<title>{{.Title}}</title>
<style>
  :root {
    --bg: #ffffff;
    --surface: #f7f8fa;
    --border: #e5e7eb;
    --text: #1f2328;
    --muted: #57606a;
    --critical: #cf222e;
    --critical-bg: #ffebe9;
    --warn: #9a6700;
    --warn-bg: #fff8c5;
    --ok: #1a7f37;
    --ok-bg: #dafbe1;
    --accent: #0969da;
    --accent-bg: #ddf4ff;
  }
  * { box-sizing: border-box; margin: 0; padding: 0; }
  body {
    font-family: -apple-system, "Segoe UI", system-ui, sans-serif;
    background: var(--bg);
    color: var(--text);
    line-height: 1.5;
    padding: 24px 16px;
  }
  .container { max-width: 800px; margin: 0 auto; }
  header { margin-bottom: 24px; border-bottom: 2px solid var(--border); padding-bottom: 16px; }
  h1 { font-size: 22px; font-weight: 700; color: var(--text); }
  .meta { color: var(--muted); font-size: 13px; margin-top: 4px; }
  
  .card {
    background: var(--surface);
    border: 1px solid var(--border);
    border-radius: 6px;
    padding: 16px;
    margin-bottom: 20px;
  }
  .card-title {
    font-size: 14px;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.5px;
    color: var(--muted);
    margin-bottom: 12px;
  }
  
  .grid-2 { display: grid; grid-template-columns: 1fr 1fr; gap: 12px; margin-bottom: 16px; }
  .kpi { background: var(--bg); border: 1px solid var(--border); border-radius: 6px; padding: 12px; }
  .kpi-label { font-size: 12px; color: var(--muted); }
  .kpi-value { font-size: 20px; font-weight: 700; margin-top: 2px; }
  
  .badge {
    display: inline-block;
    padding: 2px 8px;
    border-radius: 12px;
    font-size: 12px;
    font-weight: 600;
    text-transform: uppercase;
  }
  .badge-critical { background: var(--critical-bg); color: var(--critical); border: 1px solid var(--critical); }
  .badge-warn { background: var(--warn-bg); color: var(--warn); border: 1px solid var(--warn); }
  .badge-ok { background: var(--ok-bg); color: var(--ok); border: 1px solid var(--ok); }
  
  .alert-box {
    border-left: 4px solid var(--critical);
    background: var(--critical-bg);
    padding: 12px 16px;
    border-radius: 0 6px 6px 0;
    margin-top: 12px;
  }
  .alert-title { font-weight: 700; color: var(--critical); font-size: 14px; }
  .alert-desc { font-size: 13px; margin-top: 4px; color: var(--text); }
  
  table { width: 100%; border-collapse: collapse; font-size: 13px; margin-top: 8px; }
  th, td { padding: 8px 10px; text-align: left; border-bottom: 1px solid var(--border); }
  th { background: var(--surface); color: var(--muted); font-weight: 600; }
  td.num, th.num { text-align: right; }
  
  .chart-wrapper { margin: 16px 0; background: var(--bg); border: 1px solid var(--border); border-radius: 6px; padding: 12px; overflow-x: auto; }
  svg { max-width: 100%; height: auto; }
  h2.card-title, h3.proposal-title { margin: 0 0 12px 0; }
  h3.proposal-title { font-size: 14px; font-weight: 700; color: var(--accent); margin-bottom: 6px; }
  .facts { display: grid; grid-template-columns: max-content 1fr; gap: 2px 12px; font-size: 13px; margin-top: 6px; }
  .facts dt { color: var(--muted); }
  .warn-box { border-left: 4px solid var(--warn); background: var(--warn-bg); padding: 8px 12px; margin-top: 8px; font-size: 13px; border-radius: 0 6px 6px 0; }
  .delta-good { color: var(--ok); font-weight: 600; }
  .delta-bad { color: var(--critical); font-weight: 600; }
  .disclaimer { font-size: 12px; color: var(--muted); margin-top: 24px; padding-top: 12px; border-top: 1px solid var(--border); }
  ul { padding-left: 20px; font-size: 13px; }
  li { margin-bottom: 4px; }
  .intro { font-size: 14px; margin-bottom: 16px; }
  .note { font-size: 12px; color: var(--muted); margin: 6px 0; }
  details.tech { margin-bottom: 20px; font-size: 13px; color: var(--muted); }
  details.tech summary { cursor: pointer; }
</style>
</head>
<body>
<div class="container">
  <header>
    <h1>{{.Title}}</h1>
    <div class="meta">Amounts in {{.BaseCurrency}}. Dollars and pesos are converted at 1 USD = {{.FXRateCCL}} ARS (the CCL dollar).</div>
  </header>
  <main>
  <p class="intro">We imagine difficult situations, such as a sharp fall in US technology stocks or a jump in the dollar, and estimate how much your portfolio would lose in each one. These are what-if exercises, not predictions. Nothing has been bought or sold.</p>
  <!-- Executive Summary Cards -->
  <div class="grid-2">
    <div class="kpi">
      <div class="kpi-label">THE WORST CASE WE TESTED</div>
      <div class="kpi-value" style="color: {{.WorstLevelColor}};">{{.WorstDrawdownStr}}</div>
      <div style="font-size: 13px; font-weight: 600; margin-top: 4px;">{{.WorstScenarioName}}</div>
      <div style="font-size: 13px; margin-top: 4px;">{{.WorstSentence}}</div>
    </div>
    <div class="kpi">
      <div class="kpi-label">ARE YOUR INVESTMENTS REALLY SPREAD OUT?</div>
      {{if .SPOF.FalseDiversification}}
      <div class="kpi-value" style="color: var(--critical);">Not really</div>
      <div style="font-size: 13px; margin-top: 4px;">Most of your holdings react to the same thing: <strong>{{factorText .SPOF.DominantFactor}}</strong>. When it falls, they tend to fall together.</div>
      {{else}}
      <div class="kpi-value" style="color: var(--ok);">No red flag</div>
      <div style="font-size: 13px; margin-top: 4px;">Your holdings do not all depend on one thing. This is not a guarantee.</div>
      {{end}}
    </div>
  </div>
  <details class="tech">
    <summary>Technical details</summary>
    <dl class="facts">
      <dt>Most exposed to</dt><dd>{{factorText .SPOF.DominantFactor}}</dd>
      <dt>Concentration by asset (HHI)</dt><dd>{{printf "%.4f" .SPOF.HHITicker}} (1 means everything is in one asset)</dd>
      <dt>Concentration by factor (HHI)</dt><dd>{{printf "%.4f" .SPOF.HHIFactor}} (1 means everything depends on one factor)</dd>
      <dt>False diversification index</dt><dd>{{printf "%.2f" .SPOF.FDI}} (the gap between the two; higher is worse)</dd>
    </dl>
  </details>

  <!-- SPOF / False Diversification Alert -->
  {{if .SPOF.FalseDiversification}}
  <div class="card" style="border-color: var(--critical);">
    <h2 class="card-title" style="color: var(--critical);">Warning</h2>
    <div class="alert-box">
      <div class="alert-title">Your investments are less diversified than they look</div>
      <div class="alert-desc">
        You hold several different assets, but they depend on the same thing: <strong>{{factorText .SPOF.DominantFactor}}</strong>. Owning many tickers does not protect you if they all react to the same event.
        {{if .SPOF.CollapsingSymbols}}
        <div style="margin-top: 6px;"><strong>Assets that move together:</strong> {{range $i, $sym := .SPOF.CollapsingSymbols}}{{if $i}}, {{end}}{{$sym}}{{end}}</div>
        {{end}}
      </div>
    </div>
  </div>
  {{end}}

  <!-- Macro Scenarios Stress Test (Chart + Table) -->
  <div class="card">
    <h2 class="card-title">What happens in each situation</h2>
    <p class="note">Each bar is how much your portfolio would gain or lose. The longer the bar, the bigger the loss.</p>
    
    <!-- SVG Bar Chart -->
    <div class="chart-wrapper">
      <svg width="{{.SVGWidth}}" height="{{.SVGHeight}}" viewBox="0 0 {{.SVGWidth}} {{.SVGHeight}}" xmlns="http://www.w3.org/2000/svg" role="img" aria-label="Macro scenario drawdowns, current and with the proposed hedge">
        <title>Macro Scenario Drawdowns</title>
        <desc>Horizontal bar chart of the portfolio drawdown in each macro stress scenario, now and with the proposed hedge. Bar length is proportional to the drawdown, and the longest bar is the worst one. The table below has the same numbers.</desc>
        <line x1="{{.AxisX}}" y1="{{.AxisTop}}" x2="{{.AxisX}}" y2="{{.SVGHeight}}" stroke="#57606a" stroke-width="1" stroke-dasharray="4" />
        <text x="{{.AxisX}}" y="14" font-size="11" fill="#57606a" text-anchor="middle">0% baseline</text>
        {{range .SVGRows}}
        <text x="10" y="{{.LabelY}}" font-size="12" font-weight="600" fill="#1f2328">{{.ScenarioName}}</text>
        <rect x="{{.BeforeX}}" y="{{.BeforeY}}" width="{{.BeforeWidth}}" height="12" rx="2" fill="{{.BeforeColor}}" />
        <text x="{{.BeforeTextX}}" y="{{.BeforeTextY}}" font-size="11" fill="#1f2328">{{.BeforeText}}</text>
        {{if .HasAfter}}
        <rect x="{{.AfterX}}" y="{{.AfterY}}" width="{{.AfterWidth}}" height="12" rx="2" fill="{{.AfterColor}}" />
        <text x="{{.AfterTextX}}" y="{{.AfterTextY}}" font-size="11" fill="#1f2328" font-weight="600">{{.AfterText}}</text>
        {{end}}
        {{end}}
      </svg>
    </div>

    <!-- Scenarios Table Equivalent -->
    <table>
      <thead>
        <tr>
          <th scope="col">Level</th>
          <th scope="col">Situation</th>
          <th scope="col" class="num">Change in your portfolio</th>
          <th scope="col" class="num">In dollars</th>
          <th scope="col" class="num">In pesos</th>
        </tr>
      </thead>
      <tbody>
        {{range .Scenarios}}
        <tr>
          <td><span class="badge {{levelClass .DrawdownUSD}}">{{level .DrawdownUSD}}</span></td>
          <td><strong>{{.Name}}</strong></td>
          <td class="num">{{formatPercent .DrawdownUSD}}</td>
          <td class="num">{{usd .ImpactUSD}}</td>
          <td class="num">{{ars .ImpactARS}}</td>
        </tr>
        {{end}}
      </tbody>
    </table>
    <p class="note">CRITICAL: you would lose 15% or more. WARN: you would lose between 5% and 15%. OK: you would lose less than 5%, or gain.</p>
  </div>

  <!-- Antidote / Proposed Trade Section -->
  {{if .Antidote}}
  <div class="card">
    <h2 class="card-title">What you could do about it</h2>
    <p class="note">These are ideas to think about, not orders. Nothing has been bought or sold, and any order needs your explicit confirmation.</p>
    <div style="font-size: 13px; margin-bottom: 12px;">Result: <span class="badge {{statusClass .Antidote.Status}}">{{statusText .Antidote.Status}}</span></div>
    {{if .Antidote.Reason}}
    <div style="font-size: 13px; color: var(--muted); margin-bottom: 12px;">{{.Antidote.Reason}}</div>
    {{end}}

    {{range $idx, $prop := .Antidote.Proposals}}
    <div style="background: var(--bg); border: 1px solid var(--border); border-radius: 6px; padding: 12px; margin-bottom: 12px;">
      <h3 class="proposal-title">Proposal #{{inc $idx}}: Buy {{$prop.Antidote}} {{sourceText $prop}}</h3>
      <dl class="facts">
        <dt>Amount</dt><dd>{{usd $prop.AmountUSD}} ({{ars $prop.AmountARS}})</dd>
        {{with sizeNote $prop.AmountUSD $.PortfolioUSD}}<dt>Size</dt><dd>{{.}}</dd>{{end}}
        {{if $prop.SellQuantity.IsPositive}}<dt>Sell</dt><dd>{{sellText $prop}}</dd>{{end}}
        <dt>Units to buy</dt><dd>{{quantityText $prop}}</dd>
        {{if not $prop.QuotePriceUsed.IsZero}}<dt>Price used</dt><dd>{{quoteText $prop}}</dd>{{end}}
        {{if not $prop.ResidualAmount.IsZero}}<dt>Left as cash</dt><dd>{{usd $prop.ResidualAmount}}</dd>{{end}}
        <dt>Protects you from</dt><dd>{{scenarioLabel $.Names $prop.TargetScenarioID}}</dd>
      </dl>
      {{if $prop.Partial}}
      <div class="warn-box"><strong>PARTIAL.</strong> {{partialText $prop $.Names}}</div>
      {{end}}
      {{if $prop.SideEffects}}
      <div style="font-size: 12px; color: var(--warn); margin-top: 6px;">
        <strong>Be aware, this makes these situations worse:</strong>
        <ul>{{range $s := $prop.SideEffects}}<li>{{$s}}</li>{{end}}</ul>
      </div>
      {{end}}
      {{if $prop.Matrix}}
      <table style="margin-top: 8px;">
        <thead>
          <tr>
            <th scope="col">Situation</th>
            <th scope="col" class="num">Now</th>
            <th scope="col" class="num">With this proposal</th>
            <th scope="col" class="num">Change</th>
          </tr>
        </thead>
        <tbody>
          {{range $prop.Matrix}}
          <tr>
            <td>{{scenarioLabel $.Names .ScenarioID}}</td>
            <td class="num">{{formatPercent .DrawdownBefore}}</td>
            <td class="num">{{formatPercent .DrawdownAfter}}</td>
            <td class="num {{deltaClass (delta .DrawdownAfter .DrawdownBefore)}}">{{formatPercent (delta .DrawdownAfter .DrawdownBefore)}}</td>
          </tr>
          {{end}}
        </tbody>
      </table>
      {{end}}
    </div>
    {{end}}
  </div>
  {{end}}

  <!-- Portfolio Positions Breakdown -->
  {{if .Positions}}
  <div class="card">
    <h2 class="card-title">What you hold</h2>
    <p class="note">"Share of the loss" is how much of the worst-case loss comes from each holding. An asset marked as unknown is not in our catalog, so we cannot measure its risk.</p>
    <table>
      <thead>
        <tr>
          <th scope="col">Asset</th>
          <th scope="col">How well we know it</th>
          <th scope="col" class="num">Value in dollars</th>
          <th scope="col" class="num">Value in pesos</th>
          <th scope="col" class="num">Share of the loss</th>
        </tr>
      </thead>
      <tbody>
        {{range .Positions}}
        <tr>
          <td><strong>{{assetLabel .Symbol}}</strong></td>
          <td><span class="badge {{resolutionClass .Resolution}}">{{resolutionText .Resolution}}</span></td>
          <td class="num">{{usd .ValueUSD}}</td>
          <td class="num">{{ars .ValueARS}}</td>
          <td class="num">{{formatPercentRaw .LossShare}}</td>
        </tr>
        {{end}}
      </tbody>
    </table>
  </div>
  {{end}}

  <!-- Warnings & Assumptions -->
  {{if or .Warnings .Assumptions}}
  <div class="card">
    <h2 class="card-title">Things to keep in mind</h2>
    {{if .Warnings}}
    <div style="margin-bottom: 12px;">
      <strong style="font-size: 13px; color: var(--warn);">Warnings:</strong>
      <ul>
        {{range .Warnings}}
        <li style="color: var(--warn);">{{.}}</li>
        {{end}}
      </ul>
    </div>
    {{end}}
    {{if .Assumptions}}
    <div>
      <strong style="font-size: 13px; color: var(--muted);">How we calculate:</strong>
      <ul>
        {{range .Assumptions}}
        <li>{{.}}</li>
        {{end}}
      </ul>
    </div>
    {{end}}
  </div>
  {{end}}

  </main>
  <!-- Disclaimer Footer -->
  <footer class="disclaimer">
    <strong>Please read:</strong>
    this is a what-if simulation built on assumptions. It is not a prediction and it is not investment advice.
    Nothing has been bought or sold, and no proposal guarantees a result.
  </footer>
</div>
</body>
</html>
`))

// RenderHTML renders the HTML report. The output is deterministic.
func RenderHTML(data domain.ReportData) ([]byte, error) {
	// Sort scenarios worst to best (most negative DrawdownUSD first)
	scenarios := append([]domain.ScenarioResult(nil), data.Attack.Scenarios...)
	sort.SliceStable(scenarios, func(i, j int) bool {
		if scenarios[i].DrawdownUSD != scenarios[j].DrawdownUSD {
			return scenarios[i].DrawdownUSD < scenarios[j].DrawdownUSD
		}
		return scenarios[i].ID < scenarios[j].ID
	})

	var worst domain.ScenarioResult
	hasWorst := false
	for _, s := range scenarios {
		if s.ID == data.Attack.WorstScenarioID {
			worst = s
			hasWorst = true
			break
		}
	}
	if !hasWorst && len(scenarios) > 0 {
		worst = scenarios[0]
	}

	worstLvl := levelForDrawdown(worst.DrawdownUSD)
	worstColor := "#1a7f37"
	if worstLvl == LevelCritical {
		worstColor = "#cf222e"
	} else if worstLvl == LevelWarn {
		worstColor = "#9a6700"
	}

	svgRows, svgHeight := buildSVGRows(scenarios, data.Antidote)
	baseCurr := string(data.Attack.BaseCurrency)
	if baseCurr == "" {
		baseCurr = "USD"
	}

	// The portfolio value is the sum of its lines (cash included), so a
	// proposal can say when it asks for more than the whole portfolio.
	var portfolioUSD decimal.Decimal
	for _, pos := range data.Attack.Positions {
		portfolioUSD = portfolioUSD.Add(pos.ValueUSD)
	}

	viewData := htmlViewData{
		WorstSentence:     worstSentence(worst.DrawdownUSD, worst.ImpactUSD),
		PortfolioUSD:      portfolioUSD,
		Names:             scenarioNames(data.Attack.Scenarios),
		Title:             "Your portfolio stress test",
		FXRateCCL:         data.Attack.FXRateCCL.StringFixed(2),
		BaseCurrency:      baseCurr,
		WorstScenarioName: worst.Name,
		WorstScenarioID:   worst.ID,
		WorstDrawdownStr:  formatPercent(worst.DrawdownUSD),
		WorstImpactUSD:    formatUSD(worst.ImpactUSD),
		WorstLevel:        worstLvl,
		WorstLevelColor:   worstColor,
		SPOF:              data.Attack.SPOF,
		Scenarios:         scenarios,
		Positions:         data.Attack.Positions,
		Antidote:          data.Antidote,
		Warnings:          data.Attack.Warnings,
		Assumptions:       data.Attack.Assumptions,
		SVGRows:           svgRows,
		SVGHeight:         svgHeight,
		SVGWidth:          svgWidth,
		AxisX:             svgAxisX,
		AxisTop:           svgAxisTop,
	}

	var buf bytes.Buffer
	if err := htmlTmpl.Execute(&buf, viewData); err != nil {
		return nil, fmt.Errorf("rendering HTML template: %w", err)
	}

	return buf.Bytes(), nil
}
