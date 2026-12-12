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
// it says how far it gets in the target scenario when that is known.
func partialText(p domain.Proposal) string {
	text := "This hedge does not reach the target drawdown."
	for _, row := range p.Matrix {
		if row.ScenarioID == p.TargetScenarioID {
			text += fmt.Sprintf(" Drawdown reached in %s: %s.", row.ScenarioID, formatPercent(row.DrawdownAfter))
		}
	}
	return text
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
