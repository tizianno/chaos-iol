package report

import (
	"math"
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/tizianno/chaos-iol/internal/domain"
)

var ansiEscape = regexp.MustCompile("\x1b\\[[0-9;]*m")

func TestTextBar(t *testing.T) {
	t.Parallel()
	u, a := barStyleFor(false), barStyleFor(true)
	tests := []struct {
		name         string
		value, scale float64
		style        barStyle
		want         string
	}{
		{"the largest move fills the bar", -0.2762, 0.2762, u, strings.Repeat("\u2588", 12)},
		{"half of the scale is six characters", -0.5, 1, u, strings.Repeat("\u2588", 6) + strings.Repeat(" ", 6)},
		{"a gain uses the other character", 0.5, 1, u, strings.Repeat("\u2591", 6) + strings.Repeat(" ", 6)},
		{"ascii loss", -0.5, 1, a, "######      "},
		{"ascii gain", 0.5, 1, a, "++++++      "},
		// 0.2 * 12 = 2.4 rounds to 2, and 5/24 * 12 = 2.5 rounds up to 3.
		{"rounds down below the half", -0.2, 1, a, "##          "},
		{"rounds up at the half", -5.0 / 24, 1, a, "###         "},
		// 0.01 * 12 = 0.12 would round to nothing, but the move is real.
		{"a small move still shows one character", -0.01, 1, a, "#           "},
		{"a small gain still shows one character", 0.01, 1, a, "+           "},
		{"no move is an empty bar", 0, 1, a, strings.Repeat(" ", 12)},
		{"a zero scale is an empty bar", -0.5, 0, a, strings.Repeat(" ", 12)},
		{"a negative scale is an empty bar", -0.5, -1, a, strings.Repeat(" ", 12)},
		{"a value beyond the scale stops at the full bar", -3, 1, a, strings.Repeat("#", 12)},
		{"NaN value is an empty bar", math.NaN(), 1, a, strings.Repeat(" ", 12)},
		{"NaN scale is an empty bar", -0.5, math.NaN(), a, strings.Repeat(" ", 12)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := textBar(tt.value, tt.scale, tt.style)
			if got != tt.want {
				t.Errorf("textBar(%v, %v) = %q; want %q", tt.value, tt.scale, got, tt.want)
			}
			if n := utf8.RuneCountInString(got); n != barWidth {
				t.Errorf("textBar(%v, %v) has %d characters; want %d, so the columns after it line up", tt.value, tt.scale, n, barWidth)
			}
		})
	}
}

func terminalSets() map[string]domain.ReportData {
	return map[string]domain.ReportData{
		"review":                reviewData(),
		"no-hedge-needed":       noHedgeData(),
		"false-diversification": alertData(),
		"sample":                sampleReportData(),
	}
}

func render(t *testing.T, data domain.ReportData, opts TerminalOptions) string {
	t.Helper()
	out, err := RenderTerminal(data, opts)
	if err != nil {
		t.Fatalf("RenderTerminal(%+v) error = %v; want nil", opts, err)
	}
	return out
}

// Bug it catches: the escape codes of a color counting as width, which shifts
// every column after a colored one. Padding happens before coloring, so removing
// the escape codes must give exactly the text without color.
func TestRenderTerminal_ColorOnlyAddsEscapeCodes(t *testing.T) {
	t.Parallel()
	for name, data := range terminalSets() {
		for _, ascii := range []bool{false, true} {
			plain := render(t, data, TerminalOptions{ASCII: ascii})
			colored := render(t, data, TerminalOptions{Color: true, ASCII: ascii})
			if !strings.Contains(colored, "\x1b[") {
				t.Errorf("%s ascii=%v: the colored report has no escape code", name, ascii)
			}
			if strings.Contains(plain, "\x1b") {
				t.Errorf("%s ascii=%v: the report without color has an escape code", name, ascii)
			}
			if got := ansiEscape.ReplaceAllString(colored, ""); got != plain {
				t.Errorf("%s ascii=%v: the colored report minus its escape codes differs from the plain one", name, ascii)
			}
		}
	}
}

// Bug it catches: a bar character that no terminal without UTF-8 can show. The
// ASCII report is the default one with its two bar characters replaced, and
// nothing else.
func TestRenderTerminal_ASCIIIsTheSameReportWithPlainBars(t *testing.T) {
	t.Parallel()
	swap := strings.NewReplacer("\u2588", "#", "\u2591", "+")
	for name, data := range terminalSets() {
		unicode := render(t, data, TerminalOptions{})
		ascii := render(t, data, TerminalOptions{ASCII: true})
		for i := 0; i < len(ascii); i++ {
			if ascii[i] >= 0x80 {
				t.Errorf("%s: the ASCII report has a byte >= 0x80 at %d", name, i)
				break
			}
		}
		if got := swap.Replace(unicode); got != ascii {
			t.Errorf("%s: the ASCII report is not the default one with # and + for the bars", name)
		}
		if !strings.Contains(unicode, "\u2588") {
			t.Errorf("%s: the default report has no bar", name)
		}
	}
}

// A loss and a gain must read differently without color: other character, and
// the signed number beside the bar.
func TestRenderTerminal_LossAndGainBarsDiffer(t *testing.T) {
	t.Parallel()
	out := render(t, noHedgeData(), TerminalOptions{ASCII: true})
	var loss, gain string
	for _, line := range strings.Split(out, "\n") {
		switch {
		case strings.Contains(line, "CCL jump"):
			loss = line
		case strings.Contains(line, "FX compression"):
			gain = line
		}
	}
	if !strings.Contains(loss, "#") || strings.Contains(loss, "+#") || !strings.Contains(loss, "-5.89%") {
		t.Errorf("loss line = %q; want # bars and the signed -5.89%%", loss)
	}
	if !strings.Contains(gain, "+") || strings.Contains(gain, "#") || !strings.Contains(gain, "+4.02%") {
		t.Errorf("gain line = %q; want + bars and the signed +4.02%%", gain)
	}
}

// Bug it catches: a table that grows past 80 columns with a long name or a big
// portfolio, for any combination of options. Color is counted without its codes.
func TestRenderTerminal_FitsEightyColumnsWithBarsAndBigNumbers(t *testing.T) {
	t.Parallel()
	data := reviewData()
	data.Attack.Scenarios[0].Name = "A scenario with a name that is much longer than the column allows"
	data.Attack.Scenarios[0].ImpactUSD = dec("-123456789.12") // -$123,456,789.12 is 16 characters
	data.Attack.Scenarios[0].DrawdownUSD = -1                 // -100.00%
	data.Attack.Positions[0].Symbol = "A_VERY_LONG_SYMBOL"
	for _, opts := range []TerminalOptions{{}, {ASCII: true}, {Color: true}, {Color: true, ASCII: true}} {
		out := ansiEscape.ReplaceAllString(render(t, data, opts), "")
		for _, line := range strings.Split(out, "\n") {
			if n := utf8.RuneCountInString(line); n > 80 {
				t.Errorf("%+v: a line has %d columns: %q; want at most 80", opts, n, line)
			}
			if strings.HasSuffix(line, " ") {
				t.Errorf("%+v: a line ends with a space: %q", opts, line)
			}
		}
	}
}

// With no scenario moving, there is nothing to scale and no legend to explain.
func TestRenderTerminal_ScenarioLegendOnlyWhenSomethingMoves(t *testing.T) {
	t.Parallel()
	const legend = "a gain; a full bar is"
	if out := render(t, noHedgeData(), TerminalOptions{}); !strings.Contains(out, legend) {
		t.Errorf("the report has no scenario legend although scenarios move:\n%s", out)
	}
	data := noHedgeData()
	for i := range data.Attack.Scenarios {
		data.Attack.Scenarios[i].DrawdownUSD = 0
	}
	if out := render(t, data, TerminalOptions{}); strings.Contains(out, legend) {
		t.Errorf("the report has a scenario legend although no scenario moves:\n%s", out)
	}
}
