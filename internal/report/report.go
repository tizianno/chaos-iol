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

	"github.com/tizianno/chaos-iol/internal/domain"
)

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

// RenderTerminal renders the terminal report. Output is deterministic.
func RenderTerminal(data domain.ReportData, color bool) (string, error) {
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
		b.WriteString(fmt.Sprintf("Worst Scenario: %s (%s, %s USD)\n",
			colorize(fmt.Sprintf("[%s] %s (%s)", lvl, worst.Name, worst.ID), colorCode+ansiBold, color),
			formatPercent(worst.DrawdownUSD),
			worst.ImpactUSD.StringFixed(2),
		))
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
	b.WriteString(fmt.Sprintf("%-10s %-32s %14s %18s\n", "LEVEL", "SCENARIO", "DRAWDOWN", "IMPACT USD"))
	b.WriteString(fmt.Sprintf("%-10s %-32s %14s %18s\n", "-----", "--------", "--------", "----------"))

	for _, s := range scenarios {
		lvl := levelForDrawdown(s.DrawdownUSD)
		colorCode := ansiGreen
		if lvl == LevelCritical {
			colorCode = ansiRed
		} else if lvl == LevelWarn {
			colorCode = ansiYellow
		}

		name := s.Name
		if len(name) > 32 {
			name = name[:29] + "..."
		}
		b.WriteString(fmt.Sprintf("%-10s %-32s %14s %18s\n",
			colorize(fmt.Sprintf("[%s]", lvl), colorCode, color),
			name,
			formatPercent(s.DrawdownUSD),
			s.ImpactUSD.StringFixed(2),
		))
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

		b.WriteString(fmt.Sprintf("Status: %s\n", data.Antidote.Status))
		if data.Antidote.Reason != "" {
			b.WriteString(fmt.Sprintf("Note:   %s\n", data.Antidote.Reason))
		}

		for i, prop := range data.Antidote.Proposals {
			b.WriteString(fmt.Sprintf("\nProposal #%d: Buy %s via %s", i+1, prop.Antidote, prop.SourceKind))
			if prop.SourceSymbol != "" {
				b.WriteString(fmt.Sprintf(" (Source: %s)", prop.SourceSymbol))
			}
			b.WriteString("\n")
			b.WriteString(fmt.Sprintf("  Amount:         $%s USD (%s ARS)\n", prop.AmountUSD.StringFixed(2), prop.AmountARS.StringFixed(2)))
			b.WriteString(fmt.Sprintf("  Est. Quantity:  %s\n", prop.EstimatedQuantity.StringFixed(4)))
			b.WriteString(fmt.Sprintf("  Target Scenario:%s\n", prop.TargetScenarioID))
			if len(prop.SideEffects) > 0 {
				b.WriteString(fmt.Sprintf("  Side Effects:   %s\n", strings.Join(prop.SideEffects, "; ")))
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
					scenName := row.ScenarioID
					if len(scenName) > 24 {
						scenName = scenName[:21] + "..."
					}
					b.WriteString(fmt.Sprintf("    %-24s %12s %12s %12s\n",
						scenName,
						formatPercent(row.DrawdownBefore),
						formatPercent(row.DrawdownAfter),
						colorize(formatPercent(delta), deltaColor, color),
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
		b.WriteString(fmt.Sprintf("%-12s %-12s %16s %12s\n", "SYMBOL", "RESOLUTION", "VALUE USD", "LOSS SHARE"))
		b.WriteString(fmt.Sprintf("%-12s %-12s %16s %12s\n", "------", "----------", "---------", "----------"))
		for _, pos := range data.Attack.Positions {
			b.WriteString(fmt.Sprintf("%-12s %-12s %16s %12s\n",
				pos.Symbol,
				pos.Resolution,
				pos.ValueUSD.StringFixed(2),
				formatPercentRaw(pos.LossShare),
			))
		}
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
			b.WriteString(fmt.Sprintf("  [WARN] %s\n", w))
		}
		for _, a := range data.Attack.Assumptions {
			b.WriteString(fmt.Sprintf("  - %s\n", a))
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
	Index        int
	Y            int
	ScenarioName string
	ScenarioID   string
	BeforeDDStr  string
	AfterDDStr   string
	HasAfter     bool
	BeforeWidth  int
	BeforeX      int
	AfterWidth   int
	AfterX       int
	BeforeColor  string
	AfterColor   string
	RowHeight    int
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
  .disclaimer { font-size: 12px; color: var(--muted); margin-top: 24px; padding-top: 12px; border-top: 1px solid var(--border); }
  ul { padding-left: 20px; font-size: 13px; }
  li { margin-bottom: 4px; }
</style>
</head>
<body>
<div class="container">
  <header>
    <h1>{{.Title}}</h1>
    <div class="meta">FX CCL Rate: <strong>{{.FXRateCCL}} ARS/USD</strong> &bull; Base Currency: <strong>{{.BaseCurrency}}</strong></div>
  </header>

  <!-- Executive Summary Cards -->
  <div class="grid-2">
    <div class="kpi">
      <div class="kpi-label">WORST MACRO SCENARIO</div>
      <div class="kpi-value" style="color: {{.WorstLevelColor}};">{{.WorstDrawdownStr}}</div>
      <div style="font-size: 13px; font-weight: 600; margin-top: 4px;">{{.WorstScenarioName}}</div>
      <div style="font-size: 12px; color: var(--muted);">Impact: {{.WorstImpactUSD}} USD</div>
    </div>
    <div class="kpi">
      <div class="kpi-label">FALSE DIVERSIFICATION (FDI)</div>
      <div class="kpi-value">{{printf "%.2f" .SPOF.FDI}}</div>
      <div style="font-size: 13px; margin-top: 4px;">Dominant: <strong>{{.SPOF.DominantFactor}}</strong></div>
      <div style="font-size: 12px; color: var(--muted);">Ticker HHI: {{printf "%.4f" .SPOF.HHITicker}} | Factor HHI: {{printf "%.4f" .SPOF.HHIFactor}}</div>
    </div>
  </div>

  <!-- SPOF / False Diversification Alert -->
  {{if .SPOF.FalseDiversification}}
  <div class="card" style="border-color: var(--critical);">
    <div class="card-title" style="color: var(--critical);">Single Point of Failure (SPOF) Alert</div>
    <div class="alert-box">
      <div class="alert-title">CRITICAL: FALSE DIVERSIFICATION DETECTED</div>
      <div class="alert-desc">
        Portfolio holds multiple tickers that depend on the single risk factor <strong>{{.SPOF.DominantFactor}}</strong> (FDI ratio: {{printf "%.2f" .SPOF.FDI}}).
        {{if .SPOF.CollapsingSymbols}}
        <div style="margin-top: 6px;"><strong>Collapsing assets:</strong> {{range $i, $sym := .SPOF.CollapsingSymbols}}{{if $i}}, {{end}}{{$sym}}{{end}}</div>
        {{end}}
      </div>
    </div>
  </div>
  {{end}}

  <!-- Macro Scenarios Stress Test (Chart + Table) -->
  <div class="card">
    <div class="card-title">Macro Scenarios Stress Test</div>
    
    <!-- SVG Bar Chart -->
    <div class="chart-wrapper">
      <svg width="{{.SVGWidth}}" height="{{.SVGHeight}}" viewBox="0 0 {{.SVGWidth}} {{.SVGHeight}}" xmlns="http://www.w3.org/2000/svg" role="img" aria-label="Macro scenario drawdowns comparison chart">
        <title>Macro Scenario Drawdowns</title>
        <desc>Horizontal bar chart illustrating portfolio drawdowns across macro stress scenarios before and after hedge antidote.</desc>
        
        <!-- Center Axis -->
        <line x1="{{.AxisX}}" y1="20" x2="{{.AxisX}}" y2="{{.SVGHeight}}" stroke="#e5e7eb" stroke-width="2" stroke-dasharray="4" />
        <text x="{{.AxisX}}" y="14" font-size="11" fill="#57606a" text-anchor="middle">0% Baseline</text>

        {{range .SVGRows}}
          <!-- Scenario Label -->
          <text x="10" y="{{.Y}}" font-size="12" font-weight="600" fill="#1f2328">{{.ScenarioName}}</text>
          
          <!-- Before Bar -->
          <rect x="{{.BeforeX}}" y="{{.Y}}" width="{{.BeforeWidth}}" height="12" rx="2" fill="{{.BeforeColor}}" />
          <text x="210" y="{{.Y}}" font-size="11" fill="#57606a" text-anchor="end">{{.BeforeDDStr}}</text>
          
          <!-- After Bar (if hedged) -->
          {{if .HasAfter}}
          <rect x="{{.AfterX}}" y="{{.Y}}" width="{{.AfterWidth}}" height="10" rx="2" fill="{{.AfterColor}}" />
          <text x="210" y="{{.Y}}" font-size="11" fill="#1a7f37" font-weight="600" text-anchor="end">{{.AfterDDStr}}</text>
          {{end}}
        {{end}}
      </svg>
    </div>

    <!-- Scenarios Table Equivalent -->
    <table>
      <thead>
        <tr>
          <th>Status</th>
          <th>Scenario</th>
          <th class="num">Drawdown USD</th>
          <th class="num">Impact USD</th>
          <th class="num">Impact ARS</th>
        </tr>
      </thead>
      <tbody>
        {{range .Scenarios}}
        <tr>
          <td><span class="badge {{levelClass .DrawdownUSD}}">{{level .DrawdownUSD}}</span></td>
          <td><strong>{{.Name}}</strong> <span style="color: var(--muted); font-size: 11px;">({{.ID}})</span></td>
          <td class="num">{{formatPercent .DrawdownUSD}}</td>
          <td class="num">${{.ImpactUSD.StringFixed 2}}</td>
          <td class="num">${{.ImpactARS.StringFixed 2}}</td>
        </tr>
        {{end}}
      </tbody>
    </table>
  </div>

  <!-- Antidote / Proposed Trade Section -->
  {{if .Antidote}}
  <div class="card">
    <div class="card-title">Hedge Proposals (Antidote)</div>
    <div style="font-size: 13px; margin-bottom: 12px;">Outcome Status: <span class="badge badge-ok">{{.Antidote.Status}}</span></div>
    {{if .Antidote.Reason}}
    <div style="font-size: 13px; color: var(--muted); margin-bottom: 12px;">{{.Antidote.Reason}}</div>
    {{end}}

    {{range $idx, $prop := .Antidote.Proposals}}
    <div style="background: var(--bg); border: 1px solid var(--border); border-radius: 6px; padding: 12px; margin-bottom: 12px;">
      <div style="font-size: 14px; font-weight: 700; color: var(--accent);">
        Proposal #{{$idx}}: Buy {{$prop.Antidote}} via {{$prop.SourceKind}}{{if $prop.SourceSymbol}} (Funded by {{$prop.SourceSymbol}}){{end}}
      </div>
      <div style="font-size: 13px; margin-top: 6px;">
        Amount: <strong>${{$prop.AmountUSD.StringFixed 2}} USD</strong> (${{$prop.AmountARS.StringFixed 2}} ARS) &bull;
        Est. Quantity: <strong>{{$prop.EstimatedQuantity.StringFixed 4}}</strong> &bull;
        Target: <strong>{{$prop.TargetScenarioID}}</strong>
      </div>
      {{if $prop.SideEffects}}
      <div style="font-size: 12px; color: var(--warn); margin-top: 4px;">
        Side Effects: {{range $s := $prop.SideEffects}}{{$s}} {{end}}
      </div>
      {{end}}

      {{if $prop.Matrix}}
      <table style="margin-top: 8px;">
        <thead>
          <tr>
            <th>Scenario</th>
            <th class="num">Before</th>
            <th class="num">After</th>
            <th class="num">Delta</th>
          </tr>
        </thead>
        <tbody>
          {{range $prop.Matrix}}
          <tr>
            <td>{{.ScenarioID}}</td>
            <td class="num">{{formatPercent .DrawdownBefore}}</td>
            <td class="num">{{formatPercent .DrawdownAfter}}</td>
            <td class="num" style="color: var(--ok); font-weight: 600;">{{formatPercent (delta .DrawdownAfter .DrawdownBefore)}}</td>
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
    <div class="card-title">Portfolio Positions &amp; Loss Attribution</div>
    <table>
      <thead>
        <tr>
          <th>Symbol</th>
          <th>Resolution</th>
          <th class="num">Value USD</th>
          <th class="num">Value ARS</th>
          <th class="num">Loss Share</th>
        </tr>
      </thead>
      <tbody>
        {{range .Positions}}
        <tr>
          <td><strong>{{.Symbol}}</strong></td>
          <td><span class="badge badge-ok">{{.Resolution}}</span></td>
          <td class="num">${{.ValueUSD.StringFixed 2}}</td>
          <td class="num">${{.ValueARS.StringFixed 2}}</td>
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
    <div class="card-title">Warnings &amp; Model Assumptions</div>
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
      <strong style="font-size: 13px; color: var(--muted);">Assumptions:</strong>
      <ul>
        {{range .Assumptions}}
        <li>{{.}}</li>
        {{end}}
      </ul>
    </div>
    {{end}}
  </div>
  {{end}}

  <!-- Disclaimer Footer -->
  <div class="disclaimer">
    <strong>Financial Chaos Engineering Stress Test Notice:</strong>
    This stress test is generated deterministically using sector and macro sensitivity factor models.
    Betas and macro shocks are calibrated reference assumptions, not forecasts or investment advice.
    Hedge proposals represent simulated risk-mitigation allocations and do not guarantee returns.
  </div>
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

	// Prepare SVG Bar Rows
	// Axis X at 450 (width 700). Max scale is 50% = 220px.
	const (
		svgWidth  = 720
		axisX     = 460
		maxPx     = 220.0
		rowHeight = 48
	)

	// Map after drawdowns if proposal matrix exists
	afterMap := make(map[string]float64)
	if data.Antidote != nil && len(data.Antidote.Proposals) > 0 {
		for _, m := range data.Antidote.Proposals[0].Matrix {
			afterMap[m.ScenarioID] = m.DrawdownAfter
		}
	}

	svgRows := make([]svgBarRow, len(scenarios))
	for i, s := range scenarios {
		yBase := 40 + i*rowHeight

		// Scale: 100% drawdown = maxPx
		beforeFrac := math.Abs(s.DrawdownUSD)
		if beforeFrac > 1.0 {
			beforeFrac = 1.0
		}
		beforeWidth := int(beforeFrac * maxPx)
		if beforeWidth < 2 && math.Abs(s.DrawdownUSD) > 0.001 {
			beforeWidth = 2
		}

		// Negative drawdowns go left of axisX
		beforeX := axisX - beforeWidth
		if s.DrawdownUSD > 0 {
			beforeX = axisX
		}

		beforeColor := "#cf222e" // critical red
		if s.DrawdownUSD > -0.05 {
			beforeColor = "#1a7f37" // green
		} else if s.DrawdownUSD > -0.15 {
			beforeColor = "#9a6700" // warn yellow
		}

		row := svgBarRow{
			Index:        i,
			Y:            yBase,
			ScenarioName: s.Name,
			ScenarioID:   s.ID,
			BeforeDDStr:  formatPercent(s.DrawdownUSD),
			BeforeWidth:  beforeWidth,
			BeforeX:      beforeX,
			BeforeColor:  beforeColor,
			RowHeight:    rowHeight,
		}

		if afterDD, ok := afterMap[s.ID]; ok {
			row.HasAfter = true
			row.AfterDDStr = formatPercent(afterDD)
			afterFrac := math.Abs(afterDD)
			if afterFrac > 1.0 {
				afterFrac = 1.0
			}
			afterWidth := int(afterFrac * maxPx)
			if afterWidth < 2 && math.Abs(afterDD) > 0.001 {
				afterWidth = 2
			}
			afterX := axisX - afterWidth
			if afterDD > 0 {
				afterX = axisX
			}
			row.AfterWidth = afterWidth
			row.AfterX = afterX
			row.AfterColor = "#0969da" // blue for hedged
		}

		svgRows[i] = row
	}

	svgHeight := 50 + len(scenarios)*rowHeight

	baseCurr := string(data.Attack.BaseCurrency)
	if baseCurr == "" {
		baseCurr = "USD"
	}

	viewData := htmlViewData{
		Title:             "chaos-iol Portfolio Stress Test Report",
		FXRateCCL:         data.Attack.FXRateCCL.StringFixed(2),
		BaseCurrency:      baseCurr,
		WorstScenarioName: worst.Name,
		WorstScenarioID:   worst.ID,
		WorstDrawdownStr:  formatPercent(worst.DrawdownUSD),
		WorstImpactUSD:    worst.ImpactUSD.StringFixed(2),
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
		AxisX:             axisX,
	}

	var buf bytes.Buffer
	if err := htmlTmpl.Execute(&buf, viewData); err != nil {
		return nil, fmt.Errorf("rendering HTML template: %w", err)
	}

	return buf.Bytes(), nil
}
