// Package pipeline runs the calibration: it takes the series from a data source,
// builds the factor returns, and produces one proposal entry for each asset of
// the catalog, plus the historical episodes that back the scenario shocks. It
// does no I/O of its own. The data source is an interface, so tests run on
// synthetic series.
package pipeline

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/tizianno/chaos-iol/internal/domain"
	"github.com/tizianno/chaos-iol/tools/calibrate/estimate"
	"github.com/tizianno/chaos-iol/tools/calibrate/fit"
	"github.com/tizianno/chaos-iol/tools/calibrate/plan"
	"github.com/tizianno/chaos-iol/tools/calibrate/proposal"
)

const (
	// daysPerYear converts the days left to maturity into years.
	daysPerYear = 365.0
	// maxWindowYears and maxDurationYears bound the parameters that come from
	// the command line.
	maxWindowYears   = 15
	maxDurationYears = 50
	// bufferDays is added before the first window so that its first week has a
	// previous week to take a return from.
	bufferDays = 14
)

// Data is what the pipeline needs from the outside. source.Tiingo and
// source.ArgentinaDatos together provide it.
type Data interface {
	// DailyPrices returns the adjusted close of a US ticker.
	DailyPrices(ctx context.Context, ticker string, start, end time.Time) ([]estimate.Point, error)
	// CCL returns the daily CCL dollar, in pesos per dollar.
	CCL(ctx context.Context) ([]estimate.Point, error)
	// CountryRisk returns the daily country risk, in basis points.
	CountryRisk(ctx context.Context) ([]estimate.Point, error)
}

// Params are the choices of a run. None has a default: every value that shapes
// a number in the report is given by the person who runs the tool.
type Params struct {
	// End is the last day of the data, and the date the maturity of a LECAP is
	// measured from.
	End time.Time
	// Windows are the window lengths in years. The first one is the base, and
	// the proposal uses it; the others show how stable the result is.
	Windows []int
	// RatesFactorYears is the duration of the instrument behind ARS_RATES.
	RatesFactorYears float64
	// MoneyMarketYears is the duration of a peso money market fund.
	MoneyMarketYears float64
	// SovereignDurationYears is the modified duration that turns a change in
	// country risk into the return of AR_SOVEREIGN.
	SovereignDurationYears float64
	// Progress receives a line for each series being downloaded. Nil is silent.
	Progress func(string)
}

// Validate checks the parameters. Run calls it, and the command line calls it
// before a dry run, so the same rules apply to both.
func (p Params) Validate() error {
	if p.End.IsZero() {
		return errors.New("the end date is not set")
	}
	if len(p.Windows) == 0 {
		return errors.New("no window length is set")
	}
	seen := map[int]bool{}
	for _, w := range p.Windows {
		if w < 1 || w > maxWindowYears {
			return fmt.Errorf("window of %d years is outside 1 to %d", w, maxWindowYears)
		}
		if seen[w] {
			return fmt.Errorf("window of %d years is repeated", w)
		}
		seen[w] = true
	}
	for _, d := range []struct {
		name  string
		years float64
	}{
		{"rates factor duration", p.RatesFactorYears},
		{"money market duration", p.MoneyMarketYears},
		{"sovereign duration", p.SovereignDurationYears},
	} {
		if !(d.years > 0 && d.years <= maxDurationYears) { // the negation also rejects NaN
			return fmt.Errorf("%s of %v years is outside (0, %d]", d.name, d.years, maxDurationYears)
		}
	}
	return nil
}

func (p Params) progress(format string, args ...any) {
	if p.Progress != nil {
		p.Progress(fmt.Sprintf(format, args...))
	}
}

// Result is the outcome of a run.
type Result struct {
	// Entries has one entry per catalog asset, sorted by symbol.
	Entries  []proposal.Entry
	Episodes []proposal.Episode
	// Assumptions say how every number was produced, and what could not be
	// measured.
	Assumptions []string
}

// Tickers lists the US tickers a run downloads: the proxy of each factor and the
// series of each regression, sorted and without repeats.
func Tickers(targets []plan.Target) []string {
	set := map[string]bool{plan.ProxyUSTech: true, plan.ProxyUSBroad: true, plan.ProxyCommodities: true}
	for _, t := range targets {
		if t.Method == plan.MethodRegression {
			set[t.Ticker] = true
		}
	}
	out := make([]string, 0, len(set))
	for tk := range set {
		out = append(out, tk)
	}
	slices.Sort(out)
	return out
}

// Run calibrates every asset. A series that cannot be had keeps the asset at
// its catalog betas with a warning. A factor series that cannot be had stops the
// run, because every regression depends on it.
func Run(ctx context.Context, data Data, assets []domain.AssetProfile, scenarios []domain.Scenario, p Params) (Result, error) {
	if err := p.Validate(); err != nil {
		return Result{}, fmt.Errorf("parameters: %w", err)
	}
	p.End = time.Date(p.End.Year(), p.End.Month(), p.End.Day(), 0, 0, 0, 0, time.UTC)

	targets := plan.Build(assets)
	current := make(map[string]map[domain.RiskFactor]float64, len(assets))
	for _, a := range assets {
		current[a.Symbol] = a.Sensitivities
	}

	f, err := loadFactors(ctx, data, p)
	if err != nil {
		return Result{}, err
	}
	r := runner{data: data, p: p, factors: f, assetStart: p.End.AddDate(-slices.Max(p.Windows), 0, -bufferDays)}

	built := make(map[string]proposal.Entry, len(targets))
	for _, t := range targets {
		if t.Method == plan.MethodAlias {
			continue
		}
		e, err := r.entryFor(ctx, t, current[t.Symbol])
		if err != nil {
			return Result{}, err
		}
		built[t.Symbol] = e
	}
	for _, t := range targets {
		if t.Method == plan.MethodAlias {
			built[t.Symbol] = proposal.Alias(t, current[t.Symbol], built[t.AliasOf])
		}
	}
	entries := make([]proposal.Entry, 0, len(built))
	for _, t := range targets {
		entries = append(entries, built[t.Symbol])
	}

	episodes, notes := measureEpisodes(f, scenarios, p.SovereignDurationYears)
	return Result{Entries: entries, Episodes: episodes, Assumptions: assumptions(p, notes)}, nil
}

type runner struct {
	data       Data
	p          Params
	factors    factorData
	assetStart time.Time
}

func (r runner) entryFor(ctx context.Context, t plan.Target, current map[domain.RiskFactor]float64) (proposal.Entry, error) {
	switch t.Method {
	case plan.MethodRegression:
		return r.regress(ctx, t, current)
	case plan.MethodIdentity, plan.MethodDefinition:
		return proposal.Fixed(t, current), nil
	case plan.MethodAnalytical:
		return r.analytical(t, current), nil
	default:
		return proposal.Kept(t, current, t.Note), nil
	}
}

func (r runner) regress(ctx context.Context, t plan.Target, current map[domain.RiskFactor]float64) (proposal.Entry, error) {
	r.p.progress("downloading %s for %s", t.Ticker, t.Symbol)
	points, err := r.data.DailyPrices(ctx, t.Ticker, r.assetStart, r.p.End)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return proposal.Entry{}, ctxErr
		}
		return proposal.Kept(t, current, fmt.Sprintf("series of %s unavailable: %v", t.Ticker, err)), nil
	}
	if len(points) == 0 {
		return proposal.Kept(t, current, fmt.Sprintf("series of %s is empty", t.Ticker)), nil
	}
	series := []map[int]float64{estimate.Returns(estimate.WeeklyLevels(points))}
	for _, f := range t.Regressors {
		series = append(series, r.factors.returns[f])
	}
	weeks, rows := estimate.Align(series...)
	sample, err := fit.NewSample(weeks, rows)
	if err != nil {
		return proposal.Kept(t, current, fmt.Sprintf("sample of %s is not usable: %v", t.Ticker, err)), nil
	}
	return proposal.Regression(t, current, fit.ByWindow(sample, r.p.Windows)), nil
}

func (r runner) analytical(t plan.Target, current map[domain.RiskFactor]float64) proposal.Entry {
	var years float64
	var detail string
	switch t.Class {
	case domain.ClassLecapARS:
		maturity, err := plan.LecapMaturity(t.Symbol, r.p.End)
		if err != nil {
			return proposal.Kept(t, current, err.Error())
		}
		years = maturity.Sub(r.p.End).Hours() / 24 / daysPerYear
		detail = fmt.Sprintf("%.3f years to the maturity on %s", years, maturity.Format(time.DateOnly))
	case domain.ClassMoneyMarket:
		years = r.p.MoneyMarketYears
		detail = fmt.Sprintf("a duration of %.3f years, given by the user", years)
	default:
		return proposal.Kept(t, current, "no analytical rule for this class")
	}
	beta, err := plan.RatesBeta(years, r.p.RatesFactorYears)
	if err != nil {
		return proposal.Kept(t, current, err.Error())
	}
	if beta > plan.BetaLimit {
		return proposal.Kept(t, current, fmt.Sprintf("the analytical beta %.2f is beyond the catalog limit %.0f", beta, plan.BetaLimit))
	}
	detail += fmt.Sprintf(" over a factor duration of %.3f years", r.p.RatesFactorYears)
	return proposal.Analytical(t, current, beta, detail)
}

func assumptions(p Params, notes []string) []string {
	windows := make([]string, len(p.Windows))
	for i, w := range p.Windows {
		windows[i] = fmt.Sprintf("%d", w)
	}
	out := []string{
		fmt.Sprintf("Weekly returns up to %s, on windows of %s years. The first is the base and gives the proposal; the others show stability.", p.End.Format(time.DateOnly), strings.Join(windows, ", ")),
		"Each window is split 70/30 in time. The ridge penalty is chosen on the first 70% with walk-forward validation, and R2 out of sample is measured on the last 30%. The proposed betas are refitted on the whole window with that penalty.",
		"Factors: US_TECH is the weekly return of QQQ, US_BROAD of SPY, COMMODITIES of DBC (all adjusted close from Tiingo), and FX_CCL of the CCL dollar (ArgentinaDatos, a community service that is not official).",
		fmt.Sprintf("AR_SOVEREIGN is the weekly change in country risk (ArgentinaDatos) times minus a modified duration of %.2f years, with no carry. The beta of a share on this factor is inversely proportional to the duration chosen.", p.SovereignDurationYears),
		"ARS_RATES is never regressed. LECAPs and the money market fund get a beta equal to their duration over the duration of the factor.",
		fmt.Sprintf("ARS_RATES factor duration: %.3f years. Money market duration: %.3f years. LECAP duration is the time from %s to the maturity in the code, so it falls as the date nears.", p.RatesFactorYears, p.MoneyMarketYears, p.End.Format(time.DateOnly)),
		"Argentine shares are regressed through their US-listed ADR, in dollars, on AR_SOVEREIGN (and COMMODITIES for YPFD). Their FX_CCL beta is fixed at 1: a peso share that follows the CCL one for one does not gain or lose in dollars from a devaluation alone. US_BROAD is not a regressor for them. Shares without a liquid ADR keep the catalog betas.",
		"CEDEARs are regressed on US factors only, never on AR_SOVEREIGN or FX_CCL. QQQ and SPY are the proxies of their factors, so their beta on them is 1 by definition.",
		"Sovereign dollar bonds have a beta of 1 on AR_SOVEREIGN by definition. Cash has no factor exposure.",
		"The impact on the sample portfolios uses CASH_INJECTION with the default target. Betas are estimated on past data and are not predictions.",
	}
	for _, n := range notes {
		out = append(out, "Not measured: "+n)
	}
	return out
}
