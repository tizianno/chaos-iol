package report

import (
	"math"

	"github.com/tizianno/chaos-iol/internal/domain"
)

// Chart geometry, in SVG units. Negative drawdowns go left of the axis, with
// their value written on the empty right side, so a label never covers a bar.
const (
	svgWidth    = 720
	svgAxisX    = 330
	svgAxisTop  = 20
	svgMaxBar   = 300.0 // length of the longest bar
	svgMinScale = 0.05  // a chart of tiny drawdowns is not stretched past this
)

func barColor(dd float64) string {
	switch levelForDrawdown(dd) {
	case LevelCritical:
		return "#cf222e"
	case LevelWarn:
		return "#9a6700"
	default:
		return "#1a7f37"
	}
}

// bar returns the x position and width of a bar, and where its value is written.
func bar(dd, scale float64) (x, width, textX int) {
	width = int(math.Min(math.Abs(dd)/scale, 1) * svgMaxBar)
	if width < 2 && math.Abs(dd) > 0.001 {
		width = 2
	}
	if dd > 0 {
		return svgAxisX, width, svgAxisX + width + 8
	}
	return svgAxisX - width, width, svgAxisX + 8
}

// buildSVGRows lays out two bars per scenario when a hedge proposal exists
// (now, and with the hedge), and one otherwise. Each scenario has its own
// rows, so bars and labels never overlap. It also returns the chart height.
func buildSVGRows(scenarios []domain.ScenarioResult, antidote *domain.AntidoteResult) ([]svgBarRow, int) {
	after := make(map[string]float64)
	if antidote != nil && len(antidote.Proposals) > 0 {
		for _, m := range antidote.Proposals[0].Matrix {
			after[m.ScenarioID] = m.DrawdownAfter
		}
	}

	// One scale for the whole chart: the largest drawdown, before or after.
	scale := svgMinScale
	for _, s := range scenarios {
		scale = math.Max(scale, math.Abs(s.DrawdownUSD))
	}
	for _, dd := range after {
		scale = math.Max(scale, math.Abs(dd))
	}

	rowHeight := 44
	if len(after) > 0 {
		rowHeight = 64
	}
	rows := make([]svgBarRow, 0, len(scenarios))
	for i, s := range scenarios {
		top := 30 + i*rowHeight
		x, w, textX := bar(s.DrawdownUSD, scale)
		row := svgBarRow{
			ScenarioName: s.Name,
			LabelY:       top + 12,
			BeforeY:      top + 20,
			BeforeX:      x,
			BeforeWidth:  w,
			BeforeColor:  barColor(s.DrawdownUSD),
			BeforeText:   "Now " + formatPercent(s.DrawdownUSD),
			BeforeTextX:  textX,
			BeforeTextY:  top + 30,
		}
		if dd, ok := after[s.ID]; ok {
			ax, aw, aTextX := bar(dd, scale)
			row.HasAfter = true
			row.AfterY = top + 36
			row.AfterX, row.AfterWidth = ax, aw
			row.AfterColor = "#0969da"
			row.AfterText = "With proposal #1 (" + antidote.Proposals[0].Antidote + ") " + formatPercent(dd)
			row.AfterTextX, row.AfterTextY = aTextX, top+46
		}
		rows = append(rows, row)
	}
	return rows, 30 + len(scenarios)*rowHeight + 10
}
