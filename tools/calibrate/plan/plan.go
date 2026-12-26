// Package plan decides, for each asset in the catalog, how its betas are
// obtained: by regression on a price series, by definition, or by a formula.
// It holds the rules of the calibration and does no I/O.
package plan

import (
	"slices"

	"github.com/tizianno/chaos-iol/internal/domain"
)

// Method says where the betas of an asset come from.
type Method string

// The ways a beta is obtained.
const (
	// MethodRegression: estimated from a price series.
	MethodRegression Method = "regression"
	// MethodIdentity: the asset is the proxy of a factor, so the beta is 1 on that
	// factor by how the factor is defined.
	MethodIdentity Method = "identity"
	// MethodDefinition: true by definition, such as a sovereign bond on the
	// sovereign factor or cash on none.
	MethodDefinition Method = "definition"
	// MethodAnalytical: computed from the duration and the type of the asset.
	MethodAnalytical Method = "analytical"
	// MethodAlias: the same security under another code; it copies another asset.
	MethodAlias Method = "alias"
	// MethodKeep: there is no data source, so the catalog value stays and the
	// report says so.
	MethodKeep Method = "keep"
)

// Proxy tickers of the factors that are a US-listed fund. A factor is the
// weekly return of its proxy, so a shock of -0.18 on US_TECH means "QQQ falls
// 18%".
const (
	ProxyUSTech      = "QQQ"
	ProxyUSBroad     = "SPY"
	ProxyCommodities = "DBC"
)

// Target is one asset of the catalog and what the calibration does with it.
type Target struct {
	Symbol string
	Class  domain.AssetClass
	Native domain.Currency
	Method Method
	// Ticker is the US ticker of the price series, for a regression. For an
	// Argentine share it is the ADR, which trades in dollars.
	Ticker string
	// Regressors are the factors the regression is allowed to use, in the
	// fixed order of domain.AllFactors. ARS_RATES is never one of them.
	Regressors []domain.RiskFactor
	// Fixed holds the betas of identity and definition targets.
	Fixed map[domain.RiskFactor]float64
	// AliasOf is the symbol an alias copies.
	AliasOf string
	// Note says in a sentence why the target is handled this way.
	Note string
}

// Build returns one target per asset, sorted by symbol. Every asset gets a
// decision, even if it is "keep", so that none is silently left out.
func Build(assets []domain.AssetProfile) []Target {
	targets := make([]Target, 0, len(assets))
	for _, a := range assets {
		targets = append(targets, targetFor(a))
	}
	slices.SortFunc(targets, func(x, y Target) int {
		switch {
		case x.Symbol < y.Symbol:
			return -1
		case x.Symbol > y.Symbol:
			return 1
		default:
			return 0
		}
	})
	return targets
}

func targetFor(a domain.AssetProfile) Target {
	t := Target{Symbol: a.Symbol, Class: a.Class, Native: a.NativeCurrency}
	switch a.Class {
	case domain.ClassCEDEAR:
		return cedearTarget(t)
	case domain.ClassEquityAR:
		return argentineEquityTarget(t)
	case domain.ClassSovereignUSD:
		if a.Symbol == "AE38" {
			t.Method, t.Note = MethodKeep, "a longer bond than the factor's: its beta is a duration ratio, and there is no series for it"
			return t
		}
		t.Method, t.Fixed = MethodDefinition, map[domain.RiskFactor]float64{domain.FactorARSovereign: 1}
		t.Note = "the sovereign factor is the return of a sovereign dollar bond, so its beta is 1 by definition"
	case domain.ClassLecapARS, domain.ClassMoneyMarket:
		t.Method = MethodAnalytical
		t.Note = "ARS_RATES beta from duration; a short peso instrument has no price series worth regressing"
	case domain.ClassCash:
		t.Method, t.Fixed = MethodDefinition, map[domain.RiskFactor]float64{}
		t.Note = "cash has no factor exposure; its currency effect is in the engine"
	default:
		t.Method, t.Note = MethodKeep, "no calibration rule for this class"
	}
	return t
}

// cedearTarget handles US securities, which are dollar assets: they are
// regressed on US factors only, never on Argentine ones.
func cedearTarget(t Target) Target {
	switch t.Symbol {
	case "QQQ":
		t.Method, t.Fixed = MethodIdentity, map[domain.RiskFactor]float64{domain.FactorUSTech: 1}
		t.Note = "QQQ is the proxy of US_TECH"
		return t
	case "SPY":
		t.Method, t.Fixed = MethodIdentity, map[domain.RiskFactor]float64{domain.FactorUSBroad: 1}
		t.Note = "SPY is the proxy of US_BROAD"
		return t
	case "GOGL":
		t.Method, t.AliasOf = MethodAlias, "GOOGL"
		t.Note = "the same Alphabet CEDEAR under the code IOL uses for its dollar species"
		return t
	}
	t.Method, t.Ticker = MethodRegression, usTicker(t.Symbol)
	factors := []domain.RiskFactor{domain.FactorUSTech, domain.FactorUSBroad}
	if t.Symbol == "GLD" || t.Symbol == "XLE" {
		factors = append(factors, domain.FactorCommodities)
		t.Note = "commodity-linked: the broad commodity fund is also a regressor"
	}
	t.Regressors = inFactorOrder(factors)
	return t
}

// argentineEquityTarget handles Argentine shares. They are regressed through
// their US-listed ADR, in dollars, which avoids the peso inflation noise, on
// AR_SOVEREIGN and, for an oil company, on COMMODITIES.
//
// FX_CCL and US_BROAD are not regressors. The pass-through of a peso share is
// fixed at 1 (see Betas): in the first calibration the coefficient of an ADR on
// the CCL could not be told from 0, and a pass-through above 1 would show a gain
// in dollars from a devaluation alone. Adding US_BROAD did not clearly improve
// R2 out of sample. The record is in docs/calibration/2026-12-21.md.
func argentineEquityTarget(t Target) Target {
	adr, ok := adrTicker(t.Symbol)
	if !ok {
		t.Method, t.Note = MethodKeep, "no liquid US-listed ADR to regress"
		return t
	}
	t.Method, t.Ticker = MethodRegression, adr
	factors := []domain.RiskFactor{domain.FactorARSovereign}
	if t.Symbol == "YPFD" {
		factors = append(factors, domain.FactorCommodities)
	}
	t.Regressors = inFactorOrder(factors)
	t.Note = "peso share through its ADR, with FX_CCL fixed at 1"
	return t
}

// usTicker maps a BYMA code to the US ticker. Most are the same.
func usTicker(symbol string) string {
	if symbol == "BRKB" {
		return "BRK-B"
	}
	return symbol
}

// adrTicker maps a local share to its ADR, when it has a liquid one.
func adrTicker(symbol string) (string, bool) {
	switch symbol {
	case "GGAL", "BMA", "BBAR", "CEPU":
		return symbol, true
	case "YPFD":
		return "YPF", true
	case "PAMP":
		return "PAM", true
	case "TGSU2":
		return "TGS", true
	default:
		return "", false
	}
}

// inFactorOrder sorts factors into the fixed order of domain.AllFactors, so
// that every sum over them has the same order on every run.
func inFactorOrder(factors []domain.RiskFactor) []domain.RiskFactor {
	out := make([]domain.RiskFactor, 0, len(factors))
	for _, f := range domain.AllFactors {
		if slices.Contains(factors, f) {
			out = append(out, f)
		}
	}
	return out
}
