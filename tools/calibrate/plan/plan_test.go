package plan

import (
	"encoding/json"
	"math"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/tizianno/chaos-iol/internal/domain"
)

const epsilon = 1e-9

func loadAssets(t *testing.T) []domain.AssetProfile {
	t.Helper()
	raw, err := os.ReadFile("../../../internal/catalog/data/assets_byma.json")
	if err != nil {
		t.Fatalf("read catalog assets: %v", err)
	}
	var file struct {
		Assets []domain.AssetProfile `json:"assets"`
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatalf("decode catalog assets: %v", err)
	}
	if len(file.Assets) == 0 {
		t.Fatal("catalog has no assets")
	}
	return file.Assets
}

func bySymbol(targets []Target) map[string]Target {
	m := make(map[string]Target, len(targets))
	for _, t := range targets {
		m[t.Symbol] = t
	}
	return m
}

// A dropped asset would keep its manual betas without the report saying so.
func TestBuildCoversEveryAssetOnce(t *testing.T) {
	t.Parallel()
	assets := loadAssets(t)
	targets := Build(assets)
	if len(targets) != len(assets) {
		t.Fatalf("Build gave %d targets for %d assets", len(targets), len(assets))
	}
	seen := map[string]bool{}
	for i, tg := range targets {
		if seen[tg.Symbol] {
			t.Errorf("symbol %s has two targets", tg.Symbol)
		}
		seen[tg.Symbol] = true
		if i > 0 && targets[i-1].Symbol >= tg.Symbol {
			t.Errorf("targets not sorted: %s before %s", targets[i-1].Symbol, tg.Symbol)
		}
	}
	for _, a := range assets {
		if !seen[a.Symbol] {
			t.Errorf("asset %s has no target", a.Symbol)
		}
	}
}

// Regressing on ARS_RATES, or a CEDEAR on Argentine factors, gives a spurious
// beta that the engine would then apply to a real portfolio.
func TestRegressorMasks(t *testing.T) {
	t.Parallel()
	for _, tg := range Build(loadAssets(t)) {
		if tg.Method != MethodRegression {
			if len(tg.Regressors) != 0 {
				t.Errorf("%s: method %s has regressors %v", tg.Symbol, tg.Method, tg.Regressors)
			}
			continue
		}
		if tg.Ticker == "" {
			t.Errorf("%s: regression without a ticker", tg.Symbol)
		}
		if tg.Ticker == ProxyUSTech || tg.Ticker == ProxyUSBroad {
			t.Errorf("%s: regression on a proxy ticker %s", tg.Symbol, tg.Ticker)
		}
		if slices.Contains(tg.Regressors, domain.FactorARSRates) {
			t.Errorf("%s: ARS_RATES is a regressor", tg.Symbol)
		}
		if tg.Class == domain.ClassCEDEAR {
			for _, f := range []domain.RiskFactor{domain.FactorARSovereign, domain.FactorFXCCL} {
				if slices.Contains(tg.Regressors, f) {
					t.Errorf("%s: CEDEAR regresses on %s", tg.Symbol, f)
				}
			}
		}
		if tg.Class == domain.ClassEquityAR {
			if !slices.Contains(tg.Regressors, domain.FactorARSovereign) {
				t.Errorf("%s: Argentine share does not regress on AR_SOVEREIGN", tg.Symbol)
			}
			// FX_CCL is fixed at 1 and US_BROAD is left out: neither is estimated.
			for _, f := range []domain.RiskFactor{domain.FactorFXCCL, domain.FactorUSBroad} {
				if slices.Contains(tg.Regressors, f) {
					t.Errorf("%s: Argentine share regresses on %s", tg.Symbol, f)
				}
			}
		}
		if !slices.IsSortedFunc(tg.Regressors, func(a, b domain.RiskFactor) int {
			return slices.Index(domain.AllFactors, a) - slices.Index(domain.AllFactors, b)
		}) {
			t.Errorf("%s: regressors %v are not in factor order", tg.Symbol, tg.Regressors)
		}
	}
}

func TestBuildDecisions(t *testing.T) {
	t.Parallel()
	targets := bySymbol(Build(loadAssets(t)))
	tests := []struct {
		symbol  string
		method  Method
		ticker  string
		with    []domain.RiskFactor
		aliasOf string
	}{
		{symbol: "NVDA", method: MethodRegression, ticker: "NVDA", with: []domain.RiskFactor{domain.FactorUSTech, domain.FactorUSBroad}},
		{symbol: "QQQ", method: MethodIdentity},
		{symbol: "SPY", method: MethodIdentity},
		{symbol: "GOGL", method: MethodAlias, aliasOf: "GOOGL"},
		{symbol: "BRKB", method: MethodRegression, ticker: "BRK-B"},
		{symbol: "GLD", method: MethodRegression, ticker: "GLD", with: []domain.RiskFactor{domain.FactorCommodities}},
		{symbol: "XLE", method: MethodRegression, ticker: "XLE", with: []domain.RiskFactor{domain.FactorCommodities}},
		{symbol: "GGAL", method: MethodRegression, ticker: "GGAL"},
		{symbol: "YPFD", method: MethodRegression, ticker: "YPF", with: []domain.RiskFactor{domain.FactorCommodities}},
		{symbol: "PAMP", method: MethodRegression, ticker: "PAM"},
		{symbol: "TGSU2", method: MethodRegression, ticker: "TGS"},
		{symbol: "ALUA", method: MethodKeep},
		{symbol: "TXAR", method: MethodKeep},
		{symbol: "AL30", method: MethodDefinition},
		{symbol: "AL30D", method: MethodDefinition},
		{symbol: "GD30", method: MethodDefinition},
		{symbol: "GD30D", method: MethodDefinition},
		{symbol: "AE38", method: MethodKeep},
		{symbol: "S29E7", method: MethodAnalytical},
		{symbol: "S26F7", method: MethodAnalytical},
		{symbol: "PRCPPEB", method: MethodAnalytical},
		{symbol: "CASH_ARS", method: MethodDefinition},
		{symbol: "CASH_USD", method: MethodDefinition},
	}
	for _, tt := range tests {
		t.Run(tt.symbol, func(t *testing.T) {
			t.Parallel()
			got, ok := targets[tt.symbol]
			if !ok {
				t.Fatalf("no target for %s", tt.symbol)
			}
			if got.Method != tt.method {
				t.Errorf("%s method = %s; want %s", tt.symbol, got.Method, tt.method)
			}
			if got.Ticker != tt.ticker {
				t.Errorf("%s ticker = %q; want %q", tt.symbol, got.Ticker, tt.ticker)
			}
			if got.AliasOf != tt.aliasOf {
				t.Errorf("%s alias = %q; want %q", tt.symbol, got.AliasOf, tt.aliasOf)
			}
			for _, f := range tt.with {
				if !slices.Contains(got.Regressors, f) {
					t.Errorf("%s regressors %v miss %s", tt.symbol, got.Regressors, f)
				}
			}
		})
	}
	if got := targets["AL30"].Fixed[domain.FactorARSovereign]; got != 1 {
		t.Errorf("AL30 fixed AR_SOVEREIGN = %v; want 1", got)
	}
	if got := targets["QQQ"].Fixed[domain.FactorUSTech]; got != 1 {
		t.Errorf("QQQ fixed US_TECH = %v; want 1", got)
	}
	if got := targets["SPY"].Fixed[domain.FactorUSBroad]; got != 1 {
		t.Errorf("SPY fixed US_BROAD = %v; want 1", got)
	}
	if got := targets["GGAL"].Regressors; slices.Contains(got, domain.FactorCommodities) {
		t.Errorf("GGAL regressors %v include COMMODITIES", got)
	}
}

func TestBetas(t *testing.T) {
	t.Parallel()
	ars := Target{
		Native: domain.ARS,
		Regressors: []domain.RiskFactor{
			domain.FactorARSovereign, domain.FactorFXCCL,
		},
	}
	usd := Target{
		Native:     domain.USD,
		Regressors: []domain.RiskFactor{domain.FactorUSTech, domain.FactorUSBroad},
	}
	// The way Argentine shares are planned: FX_CCL is not estimated.
	pesoFixed := Target{
		Native:     domain.ARS,
		Regressors: []domain.RiskFactor{domain.FactorARSovereign, domain.FactorCommodities},
	}
	tests := []struct {
		name        string
		target      Target
		coef        map[domain.RiskFactor]float64
		want        map[domain.RiskFactor]float64
		wantClamped []domain.RiskFactor
	}{
		{
			name:   "peso share gets one plus gamma",
			target: ars,
			coef:   map[domain.RiskFactor]float64{domain.FactorARSovereign: 0.4, domain.FactorFXCCL: -0.3},
			want:   map[domain.RiskFactor]float64{domain.FactorARSovereign: 0.4, domain.FactorFXCCL: 0.7},
		},
		{
			name:   "peso share without an FX regressor follows the CCL one for one",
			target: pesoFixed,
			coef:   map[domain.RiskFactor]float64{domain.FactorARSovereign: 1.46, domain.FactorCommodities: 0.81},
			want:   map[domain.RiskFactor]float64{domain.FactorARSovereign: 1.46, domain.FactorCommodities: 0.81, domain.FactorFXCCL: 1},
		},
		{
			name:   "dollar asset has FX forced to zero",
			target: usd,
			coef:   map[domain.RiskFactor]float64{domain.FactorUSTech: 1.2, domain.FactorUSBroad: 0.1},
			want:   map[domain.RiskFactor]float64{domain.FactorUSTech: 1.2, domain.FactorUSBroad: 0.1, domain.FactorFXCCL: 0},
		},
		{
			name:        "beta beyond the limit is cut and reported",
			target:      usd,
			coef:        map[domain.RiskFactor]float64{domain.FactorUSTech: 7, domain.FactorUSBroad: -0.2},
			want:        map[domain.RiskFactor]float64{domain.FactorUSTech: 5, domain.FactorUSBroad: -0.2, domain.FactorFXCCL: 0},
			wantClamped: []domain.RiskFactor{domain.FactorUSTech},
		},
		{
			name:        "negative beta beyond the limit is cut and reported",
			target:      usd,
			coef:        map[domain.RiskFactor]float64{domain.FactorUSTech: -6, domain.FactorUSBroad: 0},
			want:        map[domain.RiskFactor]float64{domain.FactorUSTech: -5, domain.FactorUSBroad: 0, domain.FactorFXCCL: 0},
			wantClamped: []domain.RiskFactor{domain.FactorUSTech},
		},
		{
			name:        "gamma that pushes one plus gamma over the limit is cut",
			target:      ars,
			coef:        map[domain.RiskFactor]float64{domain.FactorFXCCL: 4.5},
			want:        map[domain.RiskFactor]float64{domain.FactorARSovereign: 0, domain.FactorFXCCL: 5},
			wantClamped: []domain.RiskFactor{domain.FactorFXCCL},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, clamped := tt.target.Betas(tt.coef)
			if len(got) != len(tt.want) {
				t.Errorf("Betas = %v; want %v", got, tt.want)
			}
			for f, w := range tt.want {
				if math.Abs(got[f]-w) > epsilon {
					t.Errorf("Betas[%s] = %v; want %v", f, got[f], w)
				}
			}
			if !slices.Equal(clamped, tt.wantClamped) {
				t.Errorf("clamped = %v; want %v", clamped, tt.wantClamped)
			}
		})
	}
}

func TestRatesBeta(t *testing.T) {
	t.Parallel()
	got, err := RatesBeta(0.5, 0.25)
	if err != nil || math.Abs(got-2) > epsilon {
		t.Errorf("RatesBeta(0.5, 0.25) = %v, %v; want 2, nil", got, err)
	}
	if got, err := RatesBeta(0, 0.25); err != nil || got != 0 {
		t.Errorf("RatesBeta(0, 0.25) = %v, %v; want 0, nil", got, err)
	}
	for _, in := range [][2]float64{{1, 0}, {1, -1}, {-0.1, 0.25}} {
		if _, err := RatesBeta(in[0], in[1]); err == nil {
			t.Errorf("RatesBeta(%v, %v) accepted; want an error", in[0], in[1])
		}
	}
}

// +100 bps of country risk with a modified duration of 3 is a 3% price fall.
func TestSovereignReturns(t *testing.T) {
	t.Parallel()
	got := SovereignReturns(map[int]float64{1: 1000, 2: 1100, 3: 1050}, 3)
	want := map[int]float64{2: -0.03, 3: 0.015}
	if len(got) != len(want) {
		t.Fatalf("SovereignReturns = %v; want %v", got, want)
	}
	for w, v := range want {
		if math.Abs(got[w]-v) > epsilon {
			t.Errorf("SovereignReturns[%d] = %v; want %v", w, got[w], v)
		}
	}
}

func TestLecapMaturity(t *testing.T) {
	t.Parallel()
	asOf := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
	date := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }
	tests := []struct {
		name    string
		symbol  string
		asOf    time.Time
		want    time.Time
		wantErr bool
	}{
		{name: "january next year", symbol: "S29E7", asOf: asOf, want: date(2027, time.January, 29)},
		{name: "february next year", symbol: "S26F7", asOf: asOf, want: date(2027, time.February, 26)},
		{name: "same year later", symbol: "S30N6", asOf: asOf.AddDate(0, -2, 0), want: date(2026, time.November, 30)},
		{name: "matured date moves a decade", symbol: "S10E6", asOf: asOf, want: date(2036, time.January, 10)},
		{name: "maturity on asOf counts", symbol: "S12D6", asOf: asOf, want: date(2026, time.December, 12)},
		{name: "day that month lacks", symbol: "S30F7", asOf: asOf, wantErr: true},
		{name: "leap day in a plain year", symbol: "S29F7", asOf: asOf, wantErr: true},
		{name: "unknown month letter", symbol: "S29Z7", asOf: asOf, wantErr: true},
		{name: "not a lecap", symbol: "AL30", asOf: asOf, wantErr: true},
		{name: "letters instead of day", symbol: "SABE7", asOf: asOf, wantErr: true},
		{name: "letter instead of year digit", symbol: "S29EX", asOf: asOf, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := LecapMaturity(tt.symbol, tt.asOf)
			if (err != nil) != tt.wantErr {
				t.Fatalf("LecapMaturity(%q) error = %v; wantErr %v", tt.symbol, err, tt.wantErr)
			}
			if !tt.wantErr && !got.Equal(tt.want) {
				t.Errorf("LecapMaturity(%q) = %v; want %v", tt.symbol, got, tt.want)
			}
		})
	}
}

// Bug it catches: a peso share proposed with an FX pass-through other than 1,
// which would show a gain in dollars from a devaluation alone. The shares the
// plan sends to a regression get a pass-through of exactly 1, whatever the data.
func TestArgentineSharesHaveAFixedPassThrough(t *testing.T) {
	t.Parallel()
	n := 0
	for _, tg := range Build(loadAssets(t)) {
		if tg.Class != domain.ClassEquityAR || tg.Method != MethodRegression {
			continue
		}
		n++
		coef := map[domain.RiskFactor]float64{}
		for _, f := range tg.Regressors {
			coef[f] = 0.5
		}
		betas, clamped := tg.Betas(coef)
		if got := betas[domain.FactorFXCCL]; got != 1 || len(clamped) != 0 {
			t.Errorf("%s: FX_CCL = %v, clamped %v; want 1 and none", tg.Symbol, got, clamped)
		}
		if _, has := betas[domain.FactorUSBroad]; has {
			t.Errorf("%s: has a US_BROAD beta %v; want none", tg.Symbol, betas)
		}
	}
	if n == 0 {
		t.Fatal("no Argentine share is planned for regression")
	}
}
