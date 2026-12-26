package report

import (
	"math"
	"strings"
)

// barWidth is the width, in characters, of a proportional bar in the terminal
// report. Every bar is padded to this width so the columns after it line up.
const barWidth = 12

// barStyle holds the characters of a bar. A loss and a gain use different
// characters, so the sign never depends on color.
type barStyle struct {
	loss string
	gain string
}

// barStyleFor returns the characters to draw with. The ASCII style is for
// terminals that cannot show block characters.
func barStyleFor(ascii bool) barStyle {
	if ascii {
		return barStyle{loss: "#", gain: "+"}
	}
	return barStyle{loss: "\u2588", gain: "\u2591"} // full block and light shade
}

// textBar draws value as a share of scale in barWidth characters. A negative value
// is a loss and a positive one a gain. A value that is not zero always shows at
// least one character, so a small move is not mistaken for no move. A value
// that is zero, or a scale that is not positive, gives an empty bar.
func textBar(value, scale float64, style barStyle) string {
	if math.IsNaN(value) || math.IsNaN(scale) || scale <= 0 || value == 0 {
		return strings.Repeat(" ", barWidth)
	}
	n := int(math.Round(math.Min(math.Abs(value)/scale, 1) * barWidth))
	n = max(n, 1)
	mark := style.gain
	if value < 0 {
		mark = style.loss
	}
	return strings.Repeat(mark, n) + strings.Repeat(" ", barWidth-n)
}

// barLegend explains the characters of the scenario bars and what a full bar is.
func barLegend(style barStyle, fullBar float64) string {
	return "Bars: " + style.loss + " is a loss, " + style.gain + " a gain; " +
		"a full bar is " + formatPercentRaw(fullBar) + "."
}
