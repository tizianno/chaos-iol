package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/tizianno/chaos-iol/internal/catalog"
	"github.com/tizianno/chaos-iol/internal/domain"
)

// The cases are generated from a fixed seed, so a failure can be replayed: the
// message carries the case number, and the case is rebuilt from seed and number.
const (
	propertySeed       = 20240607
	propertyAssetCases = 5000
	propertyRunCases   = 300
)

// propertySymbols mixes catalog assets, dollar species, a LECAP, and tickers
// the catalog does not know, so every resolution level is exercised.
var propertySymbols = []string{
	"NVDA", "AAPL", "MSFT", "AMZN", "GOOGL", "META", "MELI", "SPY", "GLD", "XLE", "XLP", "KO",
	"GGAL", "YPFD", "PAMP", "AL30", "AL30D", "AL30C", "GD30", "S29E7", "PRCPPEB",
	"NVDAD", "GOGLD", "ZZUNKNOWN1", "ZZUNKNOWN2", "ABCDE",
}

func caseRNG(kind, n int) *rand.Rand {
	return rand.New(rand.NewPCG(propertySeed+uint64(kind), uint64(n)))
}

// randomAmount returns a positive amount with two decimals, between lo and hi.
func randomAmount(rng *rand.Rand, lo, hi int64) decimal.Decimal {
	return decimal.New(lo*100+rng.Int64N((hi-lo)*100), -2)
}

func randomRawPortfolio(rng *rand.Rand) domain.RawPortfolio {
	count := rng.IntN(len(propertySymbols) + 1)
	positions := make([]domain.Position, 0, count)
	for _, i := range rng.Perm(len(propertySymbols))[:count] {
		currency := domain.USD
		if rng.IntN(3) == 0 {
			currency = domain.ARS
		}
		positions = append(positions, domain.Position{
			Symbol:      propertySymbols[i],
			Quantity:    randomAmount(rng, 1, 1000),
			MarketValue: randomAmount(rng, 10, 50000),
			Currency:    currency,
		})
	}
	raw := domain.RawPortfolio{Positions: positions, FXRateCCL: randomAmount(rng, 100, 5000)}
	if rng.IntN(2) == 0 {
		raw.CashARS = randomAmount(rng, 1, 5000000)
	}
	if rng.IntN(2) == 0 {
		raw.CashUSD = randomAmount(rng, 1, 50000)
	}
	if count == 0 && raw.CashARS.IsZero() && raw.CashUSD.IsZero() {
		raw.CashUSD = randomAmount(rng, 1, 50000)
	}
	return raw
}

func mustPortfolio(t *testing.T, raw domain.RawPortfolio) domain.Portfolio {
	t.Helper()
	p, err := domain.NewPortfolio(raw)
	if err != nil {
		t.Fatalf("NewPortfolio() error = %v; want nil for a generated portfolio %+v", err, raw)
	}
	return p
}

func realEngine(t *testing.T, workers int) (*Engine, *catalog.Catalog) {
	t.Helper()
	c, err := catalog.Load()
	if err != nil {
		t.Fatalf("catalog.Load() error = %v; want nil", err)
	}
	return New(c.Scenarios(), c, 5*time.Second, workers, nil), c
}

func finite(values ...float64) bool {
	for _, v := range values {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return false
		}
	}
	return true
}

// For any asset and any shock, the pesos and dollar returns tell the same
// story: (1 + r_ARS) = (1 + r_USD) * (1 + dFX). Bug it catches: the FX shock
// counted twice, or applied in the wrong direction, for either currency.
func TestProperty_ReturnTranslationKeepsTheFXIdentity(t *testing.T) {
	t.Parallel()
	for n := 0; n < propertyAssetCases; n++ {
		rng := caseRNG(1, n)
		profile := domain.AssetProfile{Symbol: "X", Sensitivities: map[domain.RiskFactor]float64{}}
		profile.NativeCurrency = domain.USD
		if rng.IntN(2) == 0 {
			profile.NativeCurrency = domain.ARS
		}
		scenario := domain.Scenario{ID: "random", Shocks: map[domain.RiskFactor]float64{}}
		for _, f := range domain.AllFactors {
			profile.Sensitivities[f] = rng.Float64()*10 - 5
			scenario.Shocks[f] = rng.Float64()*2.4 - 0.9 // always above -1
		}
		if profile.NativeCurrency == domain.USD {
			profile.Sensitivities[domain.FactorFXCCL] = 0 // validated data never gives a dollar asset an FX beta
		}
		got, err := returnIn(profile, scenario)
		if err != nil {
			t.Fatalf("case %d: returnIn() error = %v; want nil", n, err)
		}
		dFX := scenario.Shocks[domain.FactorFXCCL]
		if !finite(got.usd, got.ars) {
			t.Fatalf("case %d: returnIn() = %+v; want finite returns", n, got)
		}
		if got.usd <= -1 || got.ars <= -1 {
			t.Errorf("case %d: returnIn() usd %v, ars %v; want both above -1", n, got.usd, got.ars)
		}
		if lhs, rhs := 1+got.ars, (1+got.usd)*(1+dFX); math.Abs(lhs-rhs) > 1e-9*math.Max(1, math.Abs(rhs)) {
			t.Errorf("case %d: 1+r_ARS = %v, (1+r_USD)*(1+dFX) = %v; want them equal (native %s)", n, lhs, rhs, profile.NativeCurrency)
		}
		native := got.usd
		if profile.NativeCurrency == domain.ARS {
			native = got.ars
		}
		if native < ClampMin-1e-12 || native > ClampMax+1e-12 {
			t.Errorf("case %d: native return %v outside [%v, %v]", n, native, ClampMin, ClampMax)
		}
	}
}

// Cash in dollars never moves in dollars, and cash in pesos loses exactly
// 1/(1+dFX) - 1 in dollars, whatever the shock is.
func TestProperty_CashReturnsDependOnlyOnTheFXShock(t *testing.T) {
	t.Parallel()
	cashUSD := domain.AssetProfile{Symbol: domain.SymbolCashUSD, NativeCurrency: domain.USD}
	cashARS := domain.AssetProfile{Symbol: domain.SymbolCashARS, NativeCurrency: domain.ARS}
	for n := 0; n < propertyAssetCases; n++ {
		rng := caseRNG(2, n)
		dFX := rng.Float64()*2.4 - 0.9
		scenario := domain.Scenario{ID: "random", Shocks: map[domain.RiskFactor]float64{domain.FactorFXCCL: dFX}}
		for _, f := range domain.AllFactors {
			if f != domain.FactorFXCCL {
				scenario.Shocks[f] = rng.Float64()*2.4 - 0.9
			}
		}
		usd, err := returnIn(cashUSD, scenario)
		if err != nil || usd.usd != 0 || !near(usd.ars, dFX) {
			t.Fatalf("case %d (dFX %v): cash USD = %+v, %v; want 0 in USD and dFX in ARS", n, dFX, usd, err)
		}
		ars, err := returnIn(cashARS, scenario)
		if err != nil || !near(ars.usd, 1/(1+dFX)-1) || ars.ars != 0 {
			t.Fatalf("case %d (dFX %v): cash ARS = %+v, %v; want %v in USD and 0 in ARS", n, dFX, ars, err, 1/(1+dFX)-1)
		}
	}
}

// checkAttack verifies what must hold for the result of any valid portfolio.
func checkAttack(t *testing.T, label string, p domain.Portfolio, got domain.AttackResult) {
	t.Helper()
	if len(got.Scenarios) == 0 || got.WorstScenarioID != got.Scenarios[0].ID {
		t.Errorf("%s: worst scenario %q, first scenario %v; want the worst listed first", label, got.WorstScenarioID, got.Scenarios)
	}
	for i, s := range got.Scenarios {
		if !finite(s.DrawdownUSD, s.DrawdownARS) {
			t.Errorf("%s: scenario %s has a non-finite drawdown (%v, %v)", label, s.ID, s.DrawdownUSD, s.DrawdownARS)
		}
		if i > 0 {
			prev := got.Scenarios[i-1]
			if prev.DrawdownUSD > s.DrawdownUSD || (prev.DrawdownUSD == s.DrawdownUSD && prev.ID > s.ID) {
				t.Errorf("%s: scenario %s (%v) is listed before %s (%v); want worst first, ties by ID", label, prev.ID, prev.DrawdownUSD, s.ID, s.DrawdownUSD)
			}
		}
	}

	// Valuation: the lines add up to the portfolio, converted at the one rate.
	expected := p.CashUSD.Add(p.CashARS.DivRound(p.FXRateCCL, 10))
	var got0 decimal.Decimal
	var tickers int
	var shareSum float64
	symbols := make([]string, 0, len(got.Positions))
	for _, pos := range got.Positions {
		got0 = got0.Add(pos.ValueUSD)
		symbols = append(symbols, pos.Symbol)
		if pos.Symbol != domain.SymbolCashARS && pos.Symbol != domain.SymbolCashUSD {
			tickers++
		}
		if !finite(pos.LossShare) || pos.LossShare < 0 || pos.LossShare > 1+epsilon {
			t.Errorf("%s: %s has loss share %v; want a finite value in [0, 1]", label, pos.Symbol, pos.LossShare)
		}
		shareSum += pos.LossShare
	}
	for _, pos := range p.Positions {
		value := pos.MarketValue
		if pos.Currency == domain.ARS {
			value = value.DivRound(p.FXRateCCL, 10)
		}
		expected = expected.Add(value)
	}
	tolerance := decimal.New(1, -2).Mul(decimal.NewFromInt(int64(len(got.Positions) + 1)))
	if got0.Sub(expected).Abs().GreaterThan(tolerance) {
		t.Errorf("%s: position values add up to %s USD; want %s within %s", label, got0, expected, tolerance)
	}
	if !slices.IsSorted(symbols) || len(slices.Compact(slices.Clone(symbols))) != len(symbols) {
		t.Errorf("%s: position symbols %v; want them sorted and unique", label, symbols)
	}
	if shareSum != 0 && math.Abs(shareSum-1) > epsilon {
		t.Errorf("%s: loss shares add up to %v; want 1, or 0 when nothing loses", label, shareSum)
	}

	spof := got.SPOF
	if !finite(spof.HHITicker, spof.HHIFactor, spof.FDI) {
		t.Errorf("%s: concentration is not finite: %+v", label, spof)
	}
	if tickers == 0 {
		if spof.HHITicker != 0 || spof.FDI != 0 {
			t.Errorf("%s: no tickers but HHI ticker %v and FDI %v; want 0 and 0", label, spof.HHITicker, spof.FDI)
		}
	} else {
		if spof.HHITicker < 1/float64(tickers)-epsilon || spof.HHITicker > 1+epsilon {
			t.Errorf("%s: HHI ticker %v with %d tickers; want it in [1/N, 1]", label, spof.HHITicker, tickers)
		}
		if spof.FDI < 0 {
			t.Errorf("%s: FDI %v; want it not negative", label, spof.FDI)
		}
	}
	if spof.HHIFactor != 0 && (spof.HHIFactor < 1/float64(len(domain.AllFactors))-epsilon || spof.HHIFactor > 1+epsilon) {
		t.Errorf("%s: HHI factor %v; want 0 or a value in [1/F, 1]", label, spof.HHIFactor)
	}
	wantAlert := tickers >= FalseDivMinAssets && spof.HHITicker < FalseDivTickerMax &&
		spof.HHIFactor > FalseDivFactorMin && len(spof.CollapsingSymbols) >= FalseDivMinCollapsing
	if spof.FalseDiversification != wantAlert {
		t.Errorf("%s: alert = %v; want %v (tickers %d, HHI ticker %v, HHI factor %v, collapsing %d)", label, spof.FalseDiversification, wantAlert, tickers, spof.HHITicker, spof.HHIFactor, len(spof.CollapsingSymbols))
	}
}

// Bug it catches: a NaN, a share that does not add up, a concentration out of
// range, a wrong order, or a valuation that does not match the input, for
// portfolios nobody thought to write a test for.
func TestProperty_AnyValidPortfolioGivesAConsistentResult(t *testing.T) {
	t.Parallel()
	e, _ := realEngine(t, 4)
	for n := 0; n < propertyRunCases; n++ {
		p := mustPortfolio(t, randomRawPortfolio(caseRNG(3, n)))
		got, err := e.Run(context.Background(), p, domain.AttackRequest{})
		if err != nil {
			t.Fatalf("case %d: Run() error = %v; want nil", n, err)
		}
		checkAttack(t, labelCase(n), p, got)
	}
}

func labelCase(n int) string { return "case " + decimal.NewFromInt(int64(n)).String() }

// Doubling every amount changes the dollars at stake and nothing else:
// drawdowns, shares, and concentration stay the same. Bug it catches: a mix of
// units, such as a quantity used where a value was meant.
func TestProperty_ScalingEveryAmountKeepsTheRatios(t *testing.T) {
	t.Parallel()
	e, _ := realEngine(t, 4)
	two := decimal.NewFromInt(2)
	for n := 0; n < propertyRunCases; n++ {
		raw := randomRawPortfolio(caseRNG(4, n))
		scaled := raw
		scaled.Positions = slices.Clone(raw.Positions)
		for i := range scaled.Positions {
			scaled.Positions[i].MarketValue = raw.Positions[i].MarketValue.Mul(two)
		}
		scaled.CashARS, scaled.CashUSD = raw.CashARS.Mul(two), raw.CashUSD.Mul(two)
		base, err := e.Run(context.Background(), mustPortfolio(t, raw), domain.AttackRequest{})
		if err != nil {
			t.Fatalf("case %d: Run() error = %v; want nil", n, err)
		}
		double, err := e.Run(context.Background(), mustPortfolio(t, scaled), domain.AttackRequest{})
		if err != nil {
			t.Fatalf("case %d: Run(x2) error = %v; want nil", n, err)
		}
		byID := make(map[string]domain.ScenarioResult, len(double.Scenarios))
		for _, s := range double.Scenarios {
			byID[s.ID] = s
		}
		for _, s := range base.Scenarios {
			d := byID[s.ID]
			if !near(s.DrawdownUSD, d.DrawdownUSD) || !near(s.DrawdownARS, d.DrawdownARS) {
				t.Errorf("case %d: %s drawdown %v (ARS %v) became %v (ARS %v) after doubling; want it unchanged", n, s.ID, s.DrawdownUSD, s.DrawdownARS, d.DrawdownUSD, d.DrawdownARS)
			}
			if s.ImpactUSD.Mul(two).Sub(d.ImpactUSD).Abs().GreaterThan(decimal.New(2, -2)) {
				t.Errorf("case %d: %s impact %s became %s after doubling; want it doubled", n, s.ID, s.ImpactUSD, d.ImpactUSD)
			}
		}
		if !near(base.SPOF.HHITicker, double.SPOF.HHITicker) || !near(base.SPOF.HHIFactor, double.SPOF.HHIFactor) || base.SPOF.FalseDiversification != double.SPOF.FalseDiversification {
			t.Errorf("case %d: concentration %+v became %+v after doubling; want it unchanged", n, base.SPOF, double.SPOF)
		}
	}
}

// Dollars in cash cannot lose in dollars, and pesos in cash lose exactly what
// the CCL shock says, for any amount and any rate.
func TestProperty_CashOnlyPortfoliosFollowTheFXShockExactly(t *testing.T) {
	t.Parallel()
	e, c := realEngine(t, 4)
	shocks := make(map[string]float64)
	for _, s := range c.Scenarios() {
		shocks[s.ID] = s.Shocks[domain.FactorFXCCL]
	}
	for n := 0; n < propertyRunCases; n++ {
		rng := caseRNG(5, n)
		fx := randomAmount(rng, 100, 5000)
		dollars, err := e.Run(context.Background(), mustPortfolio(t, domain.RawPortfolio{CashUSD: randomAmount(rng, 1, 50000), FXRateCCL: fx}), domain.AttackRequest{})
		if err != nil {
			t.Fatalf("case %d: Run(cash USD) error = %v; want nil", n, err)
		}
		for _, s := range dollars.Scenarios {
			if s.DrawdownUSD != 0 || !s.ImpactUSD.IsZero() {
				t.Errorf("case %d: cash USD in %s: drawdown %v, impact %s; want 0 and 0", n, s.ID, s.DrawdownUSD, s.ImpactUSD)
			}
		}
		pesos, err := e.Run(context.Background(), mustPortfolio(t, domain.RawPortfolio{CashARS: randomAmount(rng, 1, 5000000), FXRateCCL: fx}), domain.AttackRequest{})
		if err != nil {
			t.Fatalf("case %d: Run(cash ARS) error = %v; want nil", n, err)
		}
		for _, s := range pesos.Scenarios {
			if want := 1/(1+shocks[s.ID]) - 1; !near(s.DrawdownUSD, want) {
				t.Errorf("case %d: cash ARS in %s: drawdown %v; want %v", n, s.ID, s.DrawdownUSD, want)
			}
		}
	}
}

// The same portfolio gives the same bytes whatever the order of the positions,
// the order of the scenario list, or the number of workers. Bug it catches: a
// result that depends on a map, on goroutine order, or on input order.
func TestProperty_ResultDoesNotDependOnOrderOrWorkers(t *testing.T) {
	t.Parallel()
	one, c := realEngine(t, 1)
	many, _ := realEngine(t, 8)
	ids := make([]string, 0, len(c.Scenarios()))
	for _, s := range c.Scenarios() {
		ids = append(ids, s.ID)
	}
	encode := func(t *testing.T, label string, e *Engine, p domain.Portfolio, req domain.AttackRequest) []byte {
		t.Helper()
		got, err := e.Run(context.Background(), p, req)
		if err != nil {
			t.Fatalf("%s: Run() error = %v; want nil", label, err)
		}
		b, err := json.Marshal(got)
		if err != nil {
			t.Fatalf("%s: Marshal() error = %v; want nil", label, err)
		}
		return b
	}
	for n := 0; n < propertyRunCases/3; n++ {
		rng := caseRNG(6, n)
		raw := randomRawPortfolio(rng)
		shuffled := raw
		shuffled.Positions = slices.Clone(raw.Positions)
		rng.Shuffle(len(shuffled.Positions), func(i, j int) {
			shuffled.Positions[i], shuffled.Positions[j] = shuffled.Positions[j], shuffled.Positions[i]
		})
		permuted := slices.Clone(ids)
		rng.Shuffle(len(permuted), func(i, j int) { permuted[i], permuted[j] = permuted[j], permuted[i] })

		want := encode(t, labelCase(n), one, mustPortfolio(t, raw), domain.AttackRequest{})
		variants := map[string][]byte{
			"again":              encode(t, labelCase(n), one, mustPortfolio(t, raw), domain.AttackRequest{}),
			"8 workers":          encode(t, labelCase(n), many, mustPortfolio(t, raw), domain.AttackRequest{}),
			"shuffled positions": encode(t, labelCase(n), one, mustPortfolio(t, shuffled), domain.AttackRequest{}),
			"shuffled scenarios": encode(t, labelCase(n), one, mustPortfolio(t, raw), domain.AttackRequest{ScenarioIDs: permuted}),
		}
		for name, got := range variants {
			if !bytes.Equal(want, got) {
				t.Errorf("case %d: result with %s differs from the base run", n, name)
			}
		}
	}
}
