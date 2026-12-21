package pipeline

import (
	"context"
	"errors"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tizianno/chaos-iol/internal/domain"
	"github.com/tizianno/chaos-iol/tools/calibrate/estimate"
	"github.com/tizianno/chaos-iol/tools/calibrate/plan"
)

const epsilon = 1e-9

type betas = map[domain.RiskFactor]float64

// The synthetic series are weekly, one point per Friday, 420 weeks up to
// 2026-12-11. Each factor has a known weekly return, and the assets are built
// from them with known betas, so a correct pipeline must give the betas back.
const nWeeks = 420

var endFriday = time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)

func weekDate(k int) time.Time { return endFriday.AddDate(0, 0, -7*(nWeeks-1-k)) }

// weekOf is the inverse of weekDate for a Friday on the grid.
func weekOf(d time.Time) int { return nWeeks - 1 - int(endFriday.Sub(d).Hours()/24)/7 }

func fQQQ(k int) float64 { return 0.03 * math.Sin(0.7*float64(k)) }
func fSPY(k int) float64 { return 0.02 * math.Cos(1.1*float64(k)+0.3) }
func fDBC(k int) float64 { return 0.025 * math.Sin(0.45*float64(k)+1) }
func fCCL(k int) float64 { return 0.015*math.Cos(0.9*float64(k)+2) + 0.01 }

// fAR is the AR_SOVEREIGN return for a duration of 3 years.
func fAR(k int) float64 { return 0.02 * math.Sin(1.7*float64(k)+0.5) }

const buildDuration = 3.0

func priceSeries(r func(k int) float64) []estimate.Point {
	points := make([]estimate.Point, nWeeks)
	level := 100.0
	for k := 0; k < nWeeks; k++ {
		if k > 0 {
			level *= 1 + r(k)
		}
		points[k] = estimate.Point{Date: weekDate(k), Value: level}
	}
	return points
}

// riskSeries gives country risk whose weekly change makes fAR the return of the
// factor for a duration of buildDuration years: r = -D * d(bps) / 10000.
func riskSeries() []estimate.Point {
	points := make([]estimate.Point, nWeeks)
	level := 1000.0
	for k := 0; k < nWeeks; k++ {
		if k > 0 {
			level -= fAR(k) * 10000 / buildDuration
		}
		points[k] = estimate.Point{Date: weekDate(k), Value: level}
	}
	return points
}

type fakeData struct {
	prices   map[string][]estimate.Point
	ccl      []estimate.Point
	risk     []estimate.Point
	onPrices func(ticker string) error
	// ranges records the dates each ticker was asked for.
	ranges map[string][2]time.Time
}

func newFakeData() *fakeData {
	return &fakeData{
		prices: map[string][]estimate.Point{
			plan.ProxyUSTech:      priceSeries(fQQQ),
			plan.ProxyUSBroad:     priceSeries(fSPY),
			plan.ProxyCommodities: priceSeries(fDBC),
		},
		ccl:  priceSeries(fCCL),
		risk: riskSeries(),
	}
}

func (f *fakeData) DailyPrices(ctx context.Context, ticker string, start, end time.Time) ([]estimate.Point, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if f.ranges == nil {
		f.ranges = map[string][2]time.Time{}
	}
	f.ranges[ticker] = [2]time.Time{start, end}
	if f.onPrices != nil {
		if err := f.onPrices(ticker); err != nil {
			return nil, err
		}
	}
	points, ok := f.prices[ticker]
	if !ok {
		return nil, fmt.Errorf("unknown ticker %s", ticker)
	}
	return points, nil
}

func (f *fakeData) CCL(ctx context.Context) ([]estimate.Point, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return f.ccl, nil
}

func (f *fakeData) CountryRisk(ctx context.Context) ([]estimate.Point, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return f.risk, nil
}

func asset(symbol string, class domain.AssetClass, native domain.Currency, s betas) domain.AssetProfile {
	return domain.AssetProfile{Symbol: symbol, Class: class, NativeCurrency: native, Sensitivities: s}
}

func params() Params {
	return Params{
		End:                    time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC),
		Windows:                []int{5, 3, 2},
		RatesFactorYears:       0.25,
		MoneyMarketYears:       0.1,
		SovereignDurationYears: buildDuration,
	}
}

func scenarios() []domain.Scenario {
	return []domain.Scenario{
		{ID: "us_tech_crash", Shocks: betas{domain.FactorUSTech: -0.18, domain.FactorUSBroad: -0.09}},
		{ID: "oil_commodities_slump", Shocks: betas{domain.FactorCommodities: -0.12}},
		{ID: "ar_risk_shock", Shocks: betas{domain.FactorARSovereign: -0.25, domain.FactorFXCCL: 0.15}},
		{ID: "fx_jump_25", Shocks: betas{domain.FactorFXCCL: 0.25}},
	}
}

// view is what the tests need from a proposal entry.
type view struct {
	Kept     bool
	Windows  int
	Proposed betas
	Warnings []string
}

func views(res Result) map[string]view {
	m := map[string]view{}
	for _, e := range res.Entries {
		m[e.Symbol] = view{Kept: e.Kept, Windows: len(e.Windows), Proposed: e.Proposed, Warnings: e.Warnings}
	}
	return m
}

func assertBetas(t *testing.T, name string, got, want betas) {
	t.Helper()
	if len(got) != len(want) {
		t.Errorf("%s = %v; want %v", name, got, want)
		return
	}
	for f, w := range want {
		if g, ok := got[f]; !ok || math.Abs(g-w) > epsilon {
			t.Errorf("%s[%s] = %v; want %v", name, f, g, w)
		}
	}
}

// Bug it catches: any wrong wiring between the series and the regression: a
// factor mapped to the wrong proxy, a column in the wrong order, the CCL
// pass-through left as gamma, or the ADR mapped to the wrong ticker.
func TestRunRecoversKnownBetas(t *testing.T) {
	t.Parallel()
	d := newFakeData()
	d.prices["NVDA"] = priceSeries(func(k int) float64 { return 1.4*fQQQ(k) + 0.25*fSPY(k) })
	d.prices["GGAL"] = priceSeries(func(k int) float64 { return 0.5*fSPY(k) + 0.4*fAR(k) - 0.3*fCCL(k) })
	d.prices["YPF"] = priceSeries(func(k int) float64 {
		return 0.3*fDBC(k) + 0.5*fSPY(k) + 0.2*fAR(k) + 0.1*fCCL(k)
	})
	assets := []domain.AssetProfile{
		asset("NVDA", domain.ClassCEDEAR, domain.USD, betas{domain.FactorUSTech: 1.45}),
		asset("GGAL", domain.ClassEquityAR, domain.ARS, betas{domain.FactorFXCCL: 1}),
		asset("YPFD", domain.ClassEquityAR, domain.ARS, betas{domain.FactorFXCCL: 1}),
	}
	res, err := Run(context.Background(), d, assets, scenarios(), params())
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	got := views(res)
	assertBetas(t, "NVDA", got["NVDA"].Proposed, betas{domain.FactorUSTech: 1.4, domain.FactorUSBroad: 0.25, domain.FactorFXCCL: 0})
	// The CCL coefficient is -0.3, so the pass-through is 1 - 0.3 = 0.7.
	assertBetas(t, "GGAL", got["GGAL"].Proposed, betas{domain.FactorUSBroad: 0.5, domain.FactorARSovereign: 0.4, domain.FactorFXCCL: 0.7})
	assertBetas(t, "YPFD", got["YPFD"].Proposed, betas{
		domain.FactorCommodities: 0.3, domain.FactorUSBroad: 0.5, domain.FactorARSovereign: 0.2, domain.FactorFXCCL: 1.1,
	})
	for sym, e := range got {
		if e.Kept || e.Windows != 3 {
			t.Errorf("%s: kept %v, windows %d; want not kept and 3 windows", sym, e.Kept, e.Windows)
		}
	}
}

// The betas of a share on AR_SOVEREIGN scale with 1 over the duration. The data
// were built for 3 years, so with 1.5 the factor is half as big and the beta
// twice as big. The report states this, so it has to be true.
func TestSovereignDurationScalesTheBeta(t *testing.T) {
	t.Parallel()
	d := newFakeData()
	d.prices["GGAL"] = priceSeries(func(k int) float64 { return 0.5*fSPY(k) + 0.4*fAR(k) - 0.3*fCCL(k) })
	assets := []domain.AssetProfile{asset("GGAL", domain.ClassEquityAR, domain.ARS, betas{})}
	for _, tt := range []struct {
		duration float64
		want     float64
	}{{3, 0.4}, {1.5, 0.8}, {6, 0.2}} {
		p := params()
		p.SovereignDurationYears = tt.duration
		res, err := Run(context.Background(), d, assets, scenarios(), p)
		if err != nil {
			t.Fatalf("Run(duration %v): %v", tt.duration, err)
		}
		if got := views(res)["GGAL"].Proposed[domain.FactorARSovereign]; math.Abs(got-tt.want) > epsilon {
			t.Errorf("AR_SOVEREIGN beta with duration %v = %v; want %v", tt.duration, got, tt.want)
		}
	}
}

func TestRunKeepsAnAssetWithoutSeries(t *testing.T) {
	t.Parallel()
	d := newFakeData()
	d.prices["NVDA"] = priceSeries(func(k int) float64 { return 1.4 * fQQQ(k) })
	d.prices["MSFT"] = []estimate.Point{}
	assets := []domain.AssetProfile{
		asset("NVDA", domain.ClassCEDEAR, domain.USD, betas{}),
		asset("AAPL", domain.ClassCEDEAR, domain.USD, betas{domain.FactorUSTech: 1.2}),
		asset("MSFT", domain.ClassCEDEAR, domain.USD, betas{}),
	}
	res, err := Run(context.Background(), d, assets, scenarios(), params())
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	got := views(res)
	if got["NVDA"].Kept {
		t.Error("NVDA was kept; its series exists")
	}
	aapl := got["AAPL"]
	if !aapl.Kept || len(aapl.Warnings) != 1 || !strings.Contains(aapl.Warnings[0], "series of AAPL unavailable") {
		t.Errorf("AAPL = %+v; want kept with a warning about the series", aapl)
	}
	if msft := got["MSFT"]; !msft.Kept || len(msft.Warnings) != 1 || !strings.Contains(msft.Warnings[0], "series of MSFT is empty") {
		t.Errorf("MSFT = %+v; want kept with a warning that the series is empty", msft)
	}
}

func TestRunFailsWhenAFactorIsMissing(t *testing.T) {
	t.Parallel()
	assets := []domain.AssetProfile{asset("NVDA", domain.ClassCEDEAR, domain.USD, betas{})}
	tests := []struct {
		name   string
		break_ func(d *fakeData)
	}{
		{name: "proxy", break_: func(d *fakeData) { delete(d.prices, plan.ProxyUSBroad) }},
		{name: "empty proxy", break_: func(d *fakeData) { d.prices[plan.ProxyCommodities] = nil }},
		{name: "ccl", break_: func(d *fakeData) { d.ccl = nil }},
		{name: "country risk", break_: func(d *fakeData) { d.risk = nil }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			d := newFakeData()
			tt.break_(d)
			if res, err := Run(context.Background(), d, assets, scenarios(), params()); err == nil {
				t.Errorf("Run with a missing factor = %+v, nil; want an error", res)
			}
		})
	}
}

// Bug it catches: reading a cancellation in the middle of the run as one more
// missing series, which would return a report with the rest of the assets kept.
func TestRunStopsWhenTheContextEnds(t *testing.T) {
	t.Parallel()
	d := newFakeData()
	d.prices["NVDA"] = priceSeries(func(k int) float64 { return 1.4 * fQQQ(k) })
	ctx, cancel := context.WithCancel(context.Background())
	d.onPrices = func(ticker string) error {
		if ticker == "NVDA" {
			cancel()
			return context.Canceled
		}
		return nil
	}
	assets := []domain.AssetProfile{asset("NVDA", domain.ClassCEDEAR, domain.USD, betas{})}
	res, err := Run(ctx, d, assets, scenarios(), params())
	if !errors.Is(err, context.Canceled) {
		t.Errorf("Run = %+v, %v; want context.Canceled", res, err)
	}
}

func TestRunAnalyticalBetas(t *testing.T) {
	t.Parallel()
	assets := []domain.AssetProfile{
		asset("S29E7", domain.ClassLecapARS, domain.ARS, betas{domain.FactorARSRates: 0.85}),
		asset("S26F7", domain.ClassLecapARS, domain.ARS, betas{domain.FactorARSRates: 0.85}),
		asset("PRCPPEB", domain.ClassMoneyMarket, domain.ARS, betas{domain.FactorARSRates: 0.1}),
	}
	// From 2026-12-12 to 2027-01-29 there are 19 + 29 = 48 days: 48/365 = 0.1315
	// years, over a factor of 0.25 years is 0.526. To 2027-02-26 there are 19 +
	// 31 + 26 = 76 days: 76/365/0.25 = 0.833. The fund is 0.1 / 0.25 = 0.4.
	// The time of day of the end date must not change them.
	p := params()
	p.End = time.Date(2026, 12, 12, 15, 30, 0, 0, time.UTC)
	res, err := Run(context.Background(), newFakeData(), assets, scenarios(), p)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	got := views(res)
	assertBetas(t, "S29E7", got["S29E7"].Proposed, betas{domain.FactorARSRates: 0.53})
	assertBetas(t, "S26F7", got["S26F7"].Proposed, betas{domain.FactorARSRates: 0.83})
	assertBetas(t, "PRCPPEB", got["PRCPPEB"].Proposed, betas{domain.FactorARSRates: 0.4})

	// A factor so short that the beta passes the catalog limit keeps the asset.
	p = params()
	p.RatesFactorYears = 0.01
	res, err = Run(context.Background(), newFakeData(), assets, scenarios(), p)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	got = views(res)
	if !got["S29E7"].Kept || len(got["S29E7"].Warnings) != 1 || !strings.Contains(got["S29E7"].Warnings[0], "beyond the catalog limit") {
		t.Errorf("S29E7 = %+v; want kept for a beta beyond the limit", got["S29E7"])
	}
	if !got["PRCPPEB"].Kept { // 0.1 / 0.01 = 10 is also beyond the limit
		t.Errorf("PRCPPEB = %+v; want kept", got["PRCPPEB"])
	}
}

func TestRunDefinitionsAliasesAndKept(t *testing.T) {
	t.Parallel()
	d := newFakeData()
	d.prices["GOOGL"] = priceSeries(func(k int) float64 { return 1.2 * fQQQ(k) })
	assets := []domain.AssetProfile{
		asset("GOOGL", domain.ClassCEDEAR, domain.USD, betas{}),
		asset("GOGL", domain.ClassCEDEAR, domain.USD, betas{}),
		asset("QQQ", domain.ClassCEDEAR, domain.USD, betas{domain.FactorUSTech: 1.1}),
		asset("AL30", domain.ClassSovereignUSD, domain.USD, betas{domain.FactorARSovereign: 1.0}),
		asset("AE38", domain.ClassSovereignUSD, domain.USD, betas{domain.FactorARSovereign: 1.4}),
		asset("CASH_ARS", domain.ClassCash, domain.ARS, betas{}),
		asset("ALUA", domain.ClassEquityAR, domain.ARS, betas{domain.FactorFXCCL: 1}),
	}
	res, err := Run(context.Background(), d, assets, scenarios(), params())
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	got := views(res)
	assertBetas(t, "GOGL copies GOOGL", got["GOGL"].Proposed, got["GOOGL"].Proposed)
	assertBetas(t, "GOOGL", got["GOOGL"].Proposed, betas{domain.FactorUSTech: 1.2, domain.FactorUSBroad: 0, domain.FactorFXCCL: 0})
	assertBetas(t, "QQQ", got["QQQ"].Proposed, betas{domain.FactorUSTech: 1, domain.FactorFXCCL: 0})
	assertBetas(t, "AL30", got["AL30"].Proposed, betas{domain.FactorARSovereign: 1, domain.FactorFXCCL: 0})
	assertBetas(t, "CASH_ARS", got["CASH_ARS"].Proposed, betas{})
	for _, sym := range []string{"AE38", "ALUA"} {
		if !got[sym].Kept {
			t.Errorf("%s was not kept", sym)
		}
	}

	// An alias follows its source: if GOOGL has no series, GOGL is kept too.
	delete(d.prices, "GOOGL")
	res, err = Run(context.Background(), d, assets, scenarios(), params())
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	got = views(res)
	if !got["GOOGL"].Kept || !got["GOGL"].Kept {
		t.Errorf("GOOGL kept %v, GOGL kept %v; want both kept", got["GOOGL"].Kept, got["GOGL"].Kept)
	}
}

func TestRunIsDeterministicAndSorted(t *testing.T) {
	t.Parallel()
	d := newFakeData()
	d.prices["NVDA"] = priceSeries(func(k int) float64 { return 1.4*fQQQ(k) + 0.25*fSPY(k) })
	assets := []domain.AssetProfile{
		asset("S29E7", domain.ClassLecapARS, domain.ARS, betas{}),
		asset("NVDA", domain.ClassCEDEAR, domain.USD, betas{}),
		asset("AL30", domain.ClassSovereignUSD, domain.USD, betas{}),
	}
	a, err := Run(context.Background(), d, assets, scenarios(), params())
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	b, err := Run(context.Background(), d, assets, scenarios(), params())
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !reflect.DeepEqual(a, b) {
		t.Error("two runs differ")
	}
	var symbols []string
	for _, e := range a.Entries {
		symbols = append(symbols, e.Symbol)
	}
	if !slices.Equal(symbols, []string{"AL30", "NVDA", "S29E7"}) {
		t.Errorf("entries = %v; want sorted by symbol", symbols)
	}
}

func TestRunMeasuresEpisodes(t *testing.T) {
	t.Parallel()
	res, err := Run(context.Background(), newFakeData(), nil, scenarios(), params())
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(res.Episodes) != 6 {
		t.Fatalf("Episodes = %d; want 6 (notes: %v)", len(res.Episodes), res.Assumptions)
	}
	// Expected values are the compounded (or summed) weekly returns between the
	// two Fridays, computed here from the same weekly returns the data were built on.
	compound := func(f func(int) float64, from, to time.Time) float64 {
		v := 1.0
		for k := weekOf(from) + 1; k <= weekOf(to); k++ {
			v *= 1 + f(k)
		}
		return v - 1
	}
	sum := func(f func(int) float64, from, to time.Time) float64 {
		v := 0.0
		for k := weekOf(from) + 1; k <= weekOf(to); k++ {
			v += f(k)
		}
		return v
	}
	d := day
	tests := []struct {
		name  string
		want  float64
		shock float64
		scen  string
	}{
		{"US tech in 2022", compound(fQQQ, d(2021, 12, 31), d(2022, 12, 30)), -0.18, "us_tech_crash"},
		{"US broad market in 2022", compound(fSPY, d(2021, 12, 31), d(2022, 12, 30)), -0.09, "us_tech_crash"},
		{"CCL, week after the 2019 primary elections", compound(fCCL, d(2019, 8, 9), d(2019, 8, 16)), 0.15, "ar_risk_shock"},
		{"CCL, week of the December 2023 devaluation", compound(fCCL, d(2023, 12, 8), d(2023, 12, 15)), 0.25, "fx_jump_25"},
		{"Country risk, week after the 2019 primary elections", sum(fAR, d(2019, 8, 9), d(2019, 8, 16)), -0.25, "ar_risk_shock"},
	}
	byName := map[string]float64{}
	for _, e := range res.Episodes {
		byName[e.Name] = e.Realized
	}
	for _, tt := range tests {
		got, ok := byName[tt.name]
		if !ok {
			t.Errorf("episode %q missing", tt.name)
			continue
		}
		if math.Abs(got-tt.want) > 1e-4 { // Realized is rounded to 4 decimals
			t.Errorf("%s realized = %v; want %v", tt.name, got, tt.want)
		}
	}
	for _, e := range res.Episodes {
		if e.Source == "" || e.ScenarioID == "" || e.Shock == 0 {
			t.Errorf("episode %+v has no source, scenario or shock", e)
		}
		if math.Round(e.Realized*1e4)/1e4 != e.Realized {
			t.Errorf("episode %q realized %v has more than 4 decimals", e.Name, e.Realized)
		}
	}
}

// An episode the data does not reach must be said, not dropped without a word.
func TestRunExplainsEpisodesItCouldNotMeasure(t *testing.T) {
	t.Parallel()
	d := newFakeData()
	short := func(points []estimate.Point) []estimate.Point { return points[300:] } // from 2024-08
	for k, v := range d.prices {
		d.prices[k] = short(v)
	}
	d.ccl, d.risk = short(d.ccl), short(d.risk)
	res, err := Run(context.Background(), d, nil, scenarios(), params())
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(res.Episodes) != 0 {
		t.Errorf("Episodes = %d; want none", len(res.Episodes))
	}
	notes := 0
	for _, a := range res.Assumptions {
		if strings.HasPrefix(a, "Not measured: episode") {
			notes++
		}
	}
	if notes != 6 {
		t.Errorf("%d notes about episodes; want 6\n%v", notes, res.Assumptions)
	}

	// A scenario without a shock on the factor is also explained.
	res, err = Run(context.Background(), newFakeData(), nil, []domain.Scenario{{ID: "us_tech_crash", Shocks: betas{}}}, params())
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(res.Episodes) != 0 || !slices.ContainsFunc(res.Assumptions, func(a string) bool { return strings.Contains(a, "has no shock on US_TECH") }) {
		t.Errorf("Episodes = %d; want none and a note about the missing shock", len(res.Episodes))
	}
}

func TestParamsValidation(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		change func(p *Params)
	}{
		{"no end", func(p *Params) { p.End = time.Time{} }},
		{"no windows", func(p *Params) { p.Windows = nil }},
		{"window zero", func(p *Params) { p.Windows = []int{0} }},
		{"window too long", func(p *Params) { p.Windows = []int{16} }},
		{"repeated window", func(p *Params) { p.Windows = []int{5, 5} }},
		{"rates duration zero", func(p *Params) { p.RatesFactorYears = 0 }},
		{"money market negative", func(p *Params) { p.MoneyMarketYears = -1 }},
		{"sovereign NaN", func(p *Params) { p.SovereignDurationYears = math.NaN() }},
		{"sovereign too long", func(p *Params) { p.SovereignDurationYears = 51 }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			p := params()
			tt.change(&p)
			if _, err := Run(context.Background(), newFakeData(), nil, scenarios(), p); err == nil {
				t.Error("Run accepted the parameters; want an error")
			}
		})
	}
	if err := params().Validate(); err != nil {
		t.Errorf("valid parameters rejected: %v", err)
	}
	p := params()
	p.Windows, p.SovereignDurationYears = []int{15}, 50
	if err := p.Validate(); err != nil {
		t.Errorf("parameters at the limits rejected: %v", err)
	}
}

func TestTickers(t *testing.T) {
	t.Parallel()
	targets := plan.Build([]domain.AssetProfile{
		asset("NVDA", domain.ClassCEDEAR, domain.USD, nil),
		asset("QQQ", domain.ClassCEDEAR, domain.USD, nil),
		asset("BRKB", domain.ClassCEDEAR, domain.USD, nil),
		asset("GGAL", domain.ClassEquityAR, domain.ARS, nil),
		asset("YPFD", domain.ClassEquityAR, domain.ARS, nil),
		asset("ALUA", domain.ClassEquityAR, domain.ARS, nil),
		asset("AL30", domain.ClassSovereignUSD, domain.USD, nil),
		asset("GOGL", domain.ClassCEDEAR, domain.USD, nil),
	})
	got := Tickers(targets)
	want := []string{"BRK-B", "DBC", "GGAL", "NVDA", "QQQ", "SPY", "YPF"}
	if !slices.Equal(got, want) {
		t.Errorf("Tickers = %v; want %v", got, want)
	}
}

func TestLevelOnAndReturns(t *testing.T) {
	t.Parallel()
	points := []estimate.Point{
		{Date: day(2021, 12, 31), Value: 100},
		{Date: day(2022, 12, 30), Value: 67},
	}
	got, err := priceReturn(points, day(2021, 12, 31), day(2022, 12, 30))
	if err != nil || math.Abs(got+0.33) > epsilon {
		t.Errorf("priceReturn = %v, %v; want -0.33", got, err)
	}
	// A weekend date uses the last close before it.
	if v, err := levelOn(points, day(2023, 1, 1)); err != nil || v != 67 {
		t.Errorf("levelOn(2023-01-01) = %v, %v; want 67", v, err)
	}
	// An observation exactly on the date counts.
	if v, err := levelOn(points, day(2022, 12, 30)); err != nil || v != 67 {
		t.Errorf("levelOn(on the date) = %v, %v; want 67", v, err)
	}
	// 8 days is stale and 7 is not.
	if _, err := levelOn(points, day(2023, 1, 6)); err != nil {
		t.Errorf("levelOn(7 days later) failed: %v", err)
	}
	if _, err := levelOn(points, day(2023, 1, 7)); err == nil {
		t.Error("levelOn(8 days later) accepted; want an error")
	}
	if _, err := levelOn(points, day(2021, 12, 30)); err == nil {
		t.Error("levelOn(before the first point) accepted; want an error")
	}
	if _, err := levelOn(nil, day(2022, 1, 1)); err == nil {
		t.Error("levelOn(no data) accepted; want an error")
	}
	// 1000 to 1350 bps with a duration of 3 years is -3 * 350 / 10000.
	risk := []estimate.Point{{Date: day(2019, 8, 9), Value: 1000}, {Date: day(2019, 8, 16), Value: 1350}}
	if v, err := sovereignMove(risk, day(2019, 8, 9), day(2019, 8, 16), 3); err != nil || math.Abs(v+0.105) > epsilon {
		t.Errorf("sovereignMove = %v, %v; want -0.105", v, err)
	}
}

// Bug it catches: asking for too short a history, which would leave the longest
// window with fewer weeks than it claims, or for the wrong end date.
func TestRunRequestsTheRightDates(t *testing.T) {
	t.Parallel()
	d := newFakeData()
	d.prices["NVDA"] = priceSeries(func(k int) float64 { return 1.4 * fQQQ(k) })
	assets := []domain.AssetProfile{asset("NVDA", domain.ClassCEDEAR, domain.USD, betas{})}
	p := params()
	if _, err := Run(context.Background(), d, assets, scenarios(), p); err != nil {
		t.Fatalf("Run: %v", err)
	}
	// The longest window is 5 years, plus 14 days for the first return.
	if got, want := d.ranges["NVDA"], [2]time.Time{day(2021, 11, 28), p.End}; got != want {
		t.Errorf("NVDA range = %v; want %v", got, want)
	}
	// The proxies also reach back to the earliest episode, 2019-08-09, less 14 days.
	if got, want := d.ranges[plan.ProxyUSTech], [2]time.Time{day(2019, 7, 26), p.End}; got != want {
		t.Errorf("QQQ range = %v; want %v", got, want)
	}
}

// With a window longer than the episodes reach, the proxies start with the
// window, less the 14 days for the first return.
func TestRunRequestsTheLongestWindowForTheProxies(t *testing.T) {
	t.Parallel()
	d := newFakeData()
	p := params()
	p.Windows = []int{15}
	if _, err := Run(context.Background(), d, nil, scenarios(), p); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if got, want := d.ranges[plan.ProxyUSTech][0], day(2011, 11, 28); got != want {
		t.Errorf("QQQ start = %v; want %v", got, want)
	}
}

func TestRunReportsProgress(t *testing.T) {
	t.Parallel()
	d := newFakeData()
	d.prices["NVDA"] = priceSeries(func(k int) float64 { return 1.4 * fQQQ(k) })
	var lines []string
	p := params()
	p.Progress = func(s string) { lines = append(lines, s) }
	assets := []domain.AssetProfile{asset("NVDA", domain.ClassCEDEAR, domain.USD, betas{})}
	if _, err := Run(context.Background(), d, assets, scenarios(), p); err != nil {
		t.Fatalf("Run: %v", err)
	}
	want := []string{
		"downloading QQQ, the proxy of US_TECH",
		"downloading SPY, the proxy of US_BROAD",
		"downloading DBC, the proxy of COMMODITIES",
		"downloading the CCL dollar",
		"downloading country risk",
		"downloading NVDA for NVDA",
	}
	if !slices.Equal(lines, want) {
		t.Errorf("progress = %q; want %q", lines, want)
	}
}
