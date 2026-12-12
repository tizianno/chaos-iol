package report

import (
	"fmt"
	"strings"

	"github.com/shopspring/decimal"

	"github.com/tizianno/chaos-iol/internal/domain"
)

// formatMoney writes an amount with two decimals, thousands separators, and
// the sign before the prefix: -$2,265.03 or ARS 3,990,982.86. An amount that
// rounds to zero has no sign.
func formatMoney(prefix string, d decimal.Decimal) string {
	rounded := d.Round(2)
	intPart, frac, _ := strings.Cut(rounded.Abs().StringFixed(2), ".")
	var b strings.Builder
	for i, c := range intPart {
		if i > 0 && (len(intPart)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(c)
	}
	out := prefix + b.String() + "." + frac
	if rounded.IsNegative() {
		out = "-" + out
	}
	return out
}

// formatUSD writes a dollar amount: $1,234.50.
func formatUSD(d decimal.Decimal) string { return formatMoney("$", d) }

// formatARS writes a peso amount: ARS 1,234.50. It never uses the dollar sign,
// so pesos and dollars cannot be confused.
func formatARS(d decimal.Decimal) string { return formatMoney("ARS ", d) }

// wrapLines breaks text into lines of at most width columns. The first line
// starts with first and the following ones with rest. A single word longer
// than the line is kept whole.
func wrapLines(first, rest, text string, width int) []string {
	var lines []string
	line := first
	empty := true // nothing but the prefix on the current line
	for _, word := range strings.Fields(text) {
		if !empty && len([]rune(line))+1+len([]rune(word)) > width {
			lines = append(lines, line)
			line, empty = rest, true
		}
		if !empty {
			line += " "
		}
		line += word
		empty = false
	}
	return append(lines, line)
}

// truncate shortens s to at most n characters, ending with "..." when it cut.
func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-3]) + "..."
}

// writeLines writes each line followed by a newline.
func writeLines(b *strings.Builder, lines []string) {
	for _, l := range lines {
		b.WriteString(l)
		b.WriteString("\n")
	}
}

// quantityText says how many units a proposal buys. Without a quote the
// number of units is unknown, which is not the same as zero.
func quantityText(p domain.Proposal) string {
	if p.QuantityRequiresQuote {
		return "needs a quote (only the amount is known)"
	}
	return p.EstimatedQuantity.String() + " units"
}

// sellText says which units of the source position the proposal sells.
// Only a swap funded by a position sells units, so zero means no sale.
func sellText(p domain.Proposal) string {
	return fmt.Sprintf("%s units of %s at %s per unit", p.SellQuantity.String(), p.SourceSymbol, formatUSD(p.SellPriceUsed))
}

// partialText explains a partial proposal: it does not reach the target, and
// it says how far it gets in the target scenario when that is known. The
// scenario is named, because an ID means nothing to the reader.
func partialText(p domain.Proposal, names map[string]string) string {
	text := "This option does not bring the loss down to the target."
	for _, row := range p.Matrix {
		if row.ScenarioID == p.TargetScenarioID {
			text += fmt.Sprintf(" In %s, the change would be %s.", scenarioLabel(names, row.ScenarioID), formatPercent(row.DrawdownAfter))
		}
	}
	return text
}

// scenarioNames maps each scenario ID to its name.
func scenarioNames(scenarios []domain.ScenarioResult) map[string]string {
	names := make(map[string]string, len(scenarios))
	for _, s := range scenarios {
		names[s.ID] = s.Name
	}
	return names
}

// scenarioLabel returns the name of a scenario, or its ID when the name is
// unknown, so a table row is never blank.
func scenarioLabel(names map[string]string, id string) string {
	if name := names[id]; name != "" {
		return name
	}
	return id
}

// factorText names a risk factor in everyday words.
func factorText(f domain.RiskFactor) string {
	switch f {
	case domain.FactorUSTech:
		return "US technology stocks"
	case domain.FactorUSBroad:
		return "the US stock market"
	case domain.FactorFXCCL:
		return "the price of the dollar in pesos (CCL)"
	case domain.FactorARSovereign:
		return "Argentine government debt and country risk"
	case domain.FactorARSRates:
		return "peso interest rates"
	case domain.FactorCommodities:
		return "commodity prices (oil, gold, and others)"
	default:
		return string(f)
	}
}

// statusText says the outcome of a hedge search in plain words.
func statusText(s domain.Status) string {
	switch s {
	case domain.StatusProposals:
		return "We found options"
	case domain.StatusNoHedgeNeeded:
		return "No protection needed"
	case domain.StatusNoViableAntidote:
		return "No safe option found"
	default:
		return string(s)
	}
}

// resolutionText says how well the tool knows an asset.
func resolutionText(r domain.Resolution) string {
	switch r {
	case domain.ResolvedCatalog:
		return "In our catalog"
	case domain.ResolvedHeuristic:
		return "Estimated from its name"
	case domain.ResolvedFallback:
		return "Unknown: risk not measured"
	default:
		return string(r)
	}
}

// assetLabel names an asset for display. The two cash lines are internal
// symbols with underscores, which mean nothing to the reader.
func assetLabel(symbol string) string {
	switch symbol {
	case domain.SymbolCashUSD:
		return "Cash in dollars"
	case domain.SymbolCashARS:
		return "Cash in pesos"
	default:
		return symbol
	}
}

// sourceText says where the money for a proposal comes from.
func sourceText(p domain.Proposal) string {
	switch p.SourceKind {
	case domain.SourceNewMoney:
		return "with new money"
	case domain.SourceCash:
		return "with your idle cash"
	case domain.SourcePosition:
		return "by selling " + p.SourceSymbol
	default:
		return ""
	}
}

// sizeNote warns when a proposal needs more money than the whole portfolio is
// worth. It is empty otherwise.
func sizeNote(amount, portfolio decimal.Decimal) string {
	if !portfolio.IsPositive() || !amount.GreaterThan(portfolio) {
		return ""
	}
	const timesPlaces = 1
	return fmt.Sprintf("That is %s times the value of your current portfolio (%s).", amount.DivRound(portfolio, timesPlaces).StringFixed(timesPlaces), formatUSD(portfolio))
}

// worstSentence says in one sentence what the worst scenario does.
func worstSentence(drawdown float64, impact decimal.Decimal) string {
	if drawdown >= 0 {
		return "None of the situations we tested makes your portfolio lose value."
	}
	return fmt.Sprintf("Your portfolio would lose about %s of its value, roughly %s.", formatPercentRaw(-drawdown), formatUSD(impact.Neg()))
}

// deltaClass colors a change in drawdown: green when it improves and red when
// it worsens. The signed number is always printed next to it.
func deltaClass(delta float64) string {
	switch {
	case delta > 0:
		return "delta-good"
	case delta < 0:
		return "delta-bad"
	default:
		return ""
	}
}

// statusClass styles the outcome of a hedge search. Finding no viable
// antidote is a result the reader should notice, so it is a warning.
func statusClass(s domain.Status) string {
	if s == domain.StatusNoViableAntidote {
		return "badge-warn"
	}
	return "badge-ok"
}

// resolutionClass styles how an asset was classified. Only a catalog match is
// a known asset.
func resolutionClass(r domain.Resolution) string {
	if r == domain.ResolvedCatalog {
		return "badge-ok"
	}
	return "badge-warn"
}
