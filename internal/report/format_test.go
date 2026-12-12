package report

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/shopspring/decimal"
)

func TestFormatMoney(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		got  string
		want string
	}{
		{"negative dollars", formatUSD(decimal.RequireFromString("-2265.03")), "-$2,265.03"},
		{"pesos use ARS, not the dollar sign", formatARS(decimal.RequireFromString("3990982.86")), "ARS 3,990,982.86"},
		{"negative pesos", formatARS(decimal.RequireFromString("-3806237.16")), "-ARS 3,806,237.16"},
		{"small amount", formatUSD(decimal.RequireFromString("0.5")), "$0.50"},
		{"rounds to two decimals", formatUSD(decimal.RequireFromString("1234.5678")), "$1,234.57"},
		{"a loss that rounds to zero has no sign", formatUSD(decimal.RequireFromString("-0.001")), "$0.00"},
		{"exactly 1000", formatUSD(decimal.RequireFromString("1000")), "$1,000.00"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if tt.got != tt.want {
				t.Errorf("%s = %q; want %q", tt.name, tt.got, tt.want)
			}
		})
	}
}

func TestWrapLines(t *testing.T) {
	t.Parallel()

	text := "Betas and shocks are calibrated assumptions, not predictions. This is a stress test, not investment advice."
	lines := wrapLines("  - ", "    ", text, 80)
	if len(lines) < 2 {
		t.Fatalf("wrapLines() gave %d lines; want the text split", len(lines))
	}
	for _, l := range lines {
		if n := utf8.RuneCountInString(l); n > 80 {
			t.Errorf("wrapLines() line has %d columns: %q; want at most 80", n, l)
		}
	}
	if !strings.HasPrefix(lines[0], "  - ") || !strings.HasPrefix(lines[1], "    ") {
		t.Errorf("wrapLines() prefixes = %q, %q; want a bullet then an indent", lines[0], lines[1])
	}
	if got := strings.Join(strings.Fields(strings.Join(lines, " ")), " "); !strings.HasSuffix(got, "investment advice.") {
		t.Errorf("wrapLines() lost words: %q", got)
	}
}
