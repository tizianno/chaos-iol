package pipeline

import (
	"context"
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/tizianno/chaos-iol/internal/domain"
	"github.com/tizianno/chaos-iol/tools/calibrate/estimate"
	"github.com/tizianno/chaos-iol/tools/calibrate/plan"
	"github.com/tizianno/chaos-iol/tools/calibrate/proposal"
)

// maxStaleDays is how far the nearest observation may be from an episode date.
const maxStaleDays = 7

// factorData holds the weekly return of each factor, and the daily series that
// the episodes are measured on.
type factorData struct {
	returns map[domain.RiskFactor]map[int]float64
	// levels are the daily levels of the factors that are a price.
	levels map[domain.RiskFactor][]estimate.Point
	risk   []estimate.Point
}

// loadFactors downloads the five factor series. Any failure stops the run.
func loadFactors(ctx context.Context, data Data, p Params) (factorData, error) {
	start := p.End.AddDate(-slices.Max(p.Windows), 0, -bufferDays)
	for _, e := range episodeDefs() {
		if s := e.from.AddDate(0, 0, -bufferDays); s.Before(start) {
			start = s
		}
	}
	f := factorData{
		returns: make(map[domain.RiskFactor]map[int]float64, 5),
		levels:  make(map[domain.RiskFactor][]estimate.Point, 4),
	}
	proxies := []struct {
		factor domain.RiskFactor
		ticker string
	}{
		{domain.FactorUSTech, plan.ProxyUSTech},
		{domain.FactorUSBroad, plan.ProxyUSBroad},
		{domain.FactorCommodities, plan.ProxyCommodities},
	}
	for _, px := range proxies {
		p.progress("downloading %s, the proxy of %s", px.ticker, px.factor)
		points, err := data.DailyPrices(ctx, px.ticker, start, p.End)
		if err != nil {
			return factorData{}, fmt.Errorf("factor %s (%s): %w", px.factor, px.ticker, err)
		}
		if len(points) == 0 {
			return factorData{}, fmt.Errorf("factor %s (%s): no prices", px.factor, px.ticker)
		}
		f.levels[px.factor] = sortedPoints(points)
		f.returns[px.factor] = estimate.Returns(estimate.WeeklyLevels(points))
	}

	p.progress("downloading the CCL dollar")
	ccl, err := data.CCL(ctx)
	if err != nil {
		return factorData{}, fmt.Errorf("factor %s: %w", domain.FactorFXCCL, err)
	}
	if len(ccl) == 0 {
		return factorData{}, fmt.Errorf("factor %s: no prices", domain.FactorFXCCL)
	}
	f.levels[domain.FactorFXCCL] = sortedPoints(ccl)
	f.returns[domain.FactorFXCCL] = estimate.Returns(estimate.WeeklyLevels(ccl))

	p.progress("downloading country risk")
	risk, err := data.CountryRisk(ctx)
	if err != nil {
		return factorData{}, fmt.Errorf("factor %s: %w", domain.FactorARSovereign, err)
	}
	if len(risk) == 0 {
		return factorData{}, fmt.Errorf("factor %s: no data", domain.FactorARSovereign)
	}
	f.risk = sortedPoints(risk)
	f.returns[domain.FactorARSovereign] = plan.SovereignReturns(estimate.WeeklyLevels(risk), p.SovereignDurationYears)
	return f, nil
}

func sortedPoints(points []estimate.Point) []estimate.Point {
	out := slices.Clone(points)
	slices.SortFunc(out, func(a, b estimate.Point) int { return a.Date.Compare(b.Date) })
	return out
}

// episodeDef is a real episode and the scenario it is evidence for. The dates are
// Fridays or month ends, so the return is measured between two closes.
type episodeDef struct {
	name       string
	factor     domain.RiskFactor
	from, to   time.Time
	scenarioID string
}

func day(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }

// episodeDefs lists the episodes measured. They are periods, not claims about a
// peak or a trough: the report shows what the series did between the dates.
func episodeDefs() []episodeDef {
	return []episodeDef{
		{"US tech in 2022", domain.FactorUSTech, day(2021, 12, 31), day(2022, 12, 30), "us_tech_crash"},
		{"US broad market in 2022", domain.FactorUSBroad, day(2021, 12, 31), day(2022, 12, 30), "us_tech_crash"},
		{"Commodities, January to April 2020", domain.FactorCommodities, day(2019, 12, 31), day(2020, 4, 30), "oil_commodities_slump"},
		{"CCL, week after the 2019 primary elections", domain.FactorFXCCL, day(2019, 8, 9), day(2019, 8, 16), "ar_risk_shock"},
		{"Country risk, week after the 2019 primary elections", domain.FactorARSovereign, day(2019, 8, 9), day(2019, 8, 16), "ar_risk_shock"},
		{"CCL, week of the December 2023 devaluation", domain.FactorFXCCL, day(2023, 12, 8), day(2023, 12, 15), "fx_jump_25"},
	}
}

// measureEpisodes returns what each factor did in each episode. An episode that
// the data does not cover, or whose scenario has no shock on the factor, is left
// out and explained in the notes.
func measureEpisodes(f factorData, scenarios []domain.Scenario, durationYears float64) ([]proposal.Episode, []string) {
	var out []proposal.Episode
	var notes []string
	for _, def := range episodeDefs() {
		shock, ok := shockOf(scenarios, def.scenarioID, def.factor)
		if !ok {
			notes = append(notes, fmt.Sprintf("episode %q: scenario %s has no shock on %s", def.name, def.scenarioID, def.factor))
			continue
		}
		var realized float64
		var err error
		var source string
		if def.factor == domain.FactorARSovereign {
			realized, err = sovereignMove(f.risk, def.from, def.to, durationYears)
			source = fmt.Sprintf("ArgentinaDatos country risk, duration %.2f years", durationYears)
		} else {
			realized, err = priceReturn(f.levels[def.factor], def.from, def.to)
			source = sourceOf(def.factor)
		}
		if err != nil {
			notes = append(notes, fmt.Sprintf("episode %q: %v", def.name, err))
			continue
		}
		out = append(out, proposal.Episode{
			Name: def.name, Factor: def.factor, From: def.from, To: def.to,
			Realized: math.Round(realized*1e4)/1e4 + 0, ScenarioID: def.scenarioID, Shock: shock, Source: source,
		})
	}
	return out, notes
}

func sourceOf(f domain.RiskFactor) string {
	switch f {
	case domain.FactorUSTech:
		return "Tiingo " + plan.ProxyUSTech
	case domain.FactorUSBroad:
		return "Tiingo " + plan.ProxyUSBroad
	case domain.FactorCommodities:
		return "Tiingo " + plan.ProxyCommodities
	default:
		return "ArgentinaDatos CCL"
	}
}

func shockOf(scenarios []domain.Scenario, id string, f domain.RiskFactor) (float64, bool) {
	for _, s := range scenarios {
		if s.ID == id {
			v, ok := s.Shocks[f]
			return v, ok
		}
	}
	return 0, false
}

// levelOn returns the last observation on or before d. It fails when there is
// none, or when it is more than maxStaleDays old, which means the data does not
// reach that date. Points must be sorted.
func levelOn(points []estimate.Point, d time.Time) (float64, error) {
	i := slices.IndexFunc(points, func(p estimate.Point) bool { return p.Date.After(d) })
	if i < 0 {
		i = len(points)
	}
	if i == 0 {
		return 0, fmt.Errorf("no data on or before %s", d.Format(time.DateOnly))
	}
	p := points[i-1]
	if d.Sub(p.Date) > maxStaleDays*24*time.Hour {
		return 0, fmt.Errorf("the nearest data to %s is from %s", d.Format(time.DateOnly), p.Date.Format(time.DateOnly))
	}
	return p.Value, nil
}

// priceReturn is the simple return of a price between two dates.
func priceReturn(points []estimate.Point, from, to time.Time) (float64, error) {
	a, err := levelOn(points, from)
	if err != nil {
		return 0, err
	}
	b, err := levelOn(points, to)
	if err != nil {
		return 0, err
	}
	return b/a - 1, nil
}

// sovereignMove is the return of the AR_SOVEREIGN factor over a period: minus the
// duration times the change in country risk, in basis points.
func sovereignMove(risk []estimate.Point, from, to time.Time, durationYears float64) (float64, error) {
	a, err := levelOn(risk, from)
	if err != nil {
		return 0, err
	}
	b, err := levelOn(risk, to)
	if err != nil {
		return 0, err
	}
	return -durationYears * (b - a) / 10000, nil
}
