// Package catalog loads the embedded data files and resolves symbols to asset
// profiles. It performs no I/O beyond reading its embedded files.
package catalog

import (
	"bytes"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"regexp"
	"slices"
	"strings"

	"github.com/tizianno/chaos-iol/internal/domain"
)

//go:embed data/*.json
var dataFS embed.FS

// lecapPattern matches LECAP tickers such as S29E7.
var lecapPattern = regexp.MustCompile(`^S\d{2}[A-Z]\d$`)

// Profiles given to symbols that are not in the catalog. They are
// approximations, and the result always warns about them.
const (
	lecapLiquidity       = 0.9
	lecapRatesBeta       = 0.85
	moneyMarketLiquidity = 0.98
	moneyMarketRatesBeta = 0.1
	fallbackLiquidity    = 0.5
)

func isKnownFactor(f domain.RiskFactor) bool { return slices.Contains(domain.AllFactors, f) }

func isKnownClass(c domain.AssetClass) bool {
	switch c {
	case domain.ClassCEDEAR, domain.ClassEquityAR, domain.ClassSovereignUSD, domain.ClassCorpBondUSD,
		domain.ClassLecapARS, domain.ClassMoneyMarket, domain.ClassCash:
		return true
	default:
		return false
	}
}

func isKnownCurrency(c domain.Currency) bool { return c == domain.ARS || c == domain.USD }

func isKnownSettlement(s domain.Settlement) bool {
	return s == domain.SettleCI || s == domain.Settle24H || s == domain.Settle48H
}

type assetsFile struct {
	Version    string                `json:"version"`
	ReviewedOn string                `json:"reviewed_on"`
	Source     string                `json:"source"`
	Assets     []domain.AssetProfile `json:"assets"`
}

type scenariosFile struct {
	Version    string            `json:"version"`
	ReviewedOn string            `json:"reviewed_on"`
	Source     string            `json:"source"`
	Scenarios  []domain.Scenario `json:"scenarios"`
}

type antidotesFile struct {
	Version    string               `json:"version"`
	ReviewedOn string               `json:"reviewed_on"`
	Source     string               `json:"source"`
	Antidotes  []domain.AntidoteDef `json:"antidotes"`
}

// Catalog is the read-only, validated embedded data.
type Catalog struct {
	assets    map[string]domain.AssetProfile
	scenarios []domain.Scenario
	antidotes []domain.AntidoteDef
}

func decodeStrict[T any](r io.Reader) (T, error) {
	var target T
	dec := json.NewDecoder(r)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&target); err != nil {
		return target, err
	}
	if dec.More() {
		return target, errors.New("unexpected trailing data after JSON object")
	}
	return target, nil
}

// Load decodes and validates the embedded data files once, at startup.
func Load() (*Catalog, error) {
	assetsData, err := dataFS.ReadFile("data/assets_byma.json")
	if err != nil {
		return nil, fmt.Errorf("reading assets_byma.json: %w", err)
	}
	scenariosData, err := dataFS.ReadFile("data/scenarios.json")
	if err != nil {
		return nil, fmt.Errorf("reading scenarios.json: %w", err)
	}
	antidotesData, err := dataFS.ReadFile("data/antidotes.json")
	if err != nil {
		return nil, fmt.Errorf("reading antidotes.json: %w", err)
	}

	return loadFromReaders(
		bytes.NewReader(assetsData),
		bytes.NewReader(scenariosData),
		bytes.NewReader(antidotesData),
	)
}

func loadFromReaders(assetsR, scenariosR, antidotesR io.Reader) (*Catalog, error) {
	af, err := decodeStrict[assetsFile](assetsR)
	if err != nil {
		return nil, fmt.Errorf("decoding assets: %w", err)
	}
	sf, err := decodeStrict[scenariosFile](scenariosR)
	if err != nil {
		return nil, fmt.Errorf("decoding scenarios: %w", err)
	}
	df, err := decodeStrict[antidotesFile](antidotesR)
	if err != nil {
		return nil, fmt.Errorf("decoding antidotes: %w", err)
	}

	if len(af.Assets) == 0 {
		return nil, errors.New("assets catalog is empty")
	}
	if len(sf.Scenarios) == 0 {
		return nil, errors.New("scenarios catalog is empty")
	}
	if len(df.Antidotes) == 0 {
		return nil, errors.New("antidotes catalog is empty")
	}

	assetsMap := make(map[string]domain.AssetProfile, len(af.Assets))
	for _, a := range af.Assets {
		if a.Symbol == "" {
			return nil, errors.New("asset symbol cannot be empty")
		}
		norm := domain.NormalizeSymbol(a.Symbol)
		if norm != a.Symbol {
			return nil, fmt.Errorf("asset symbol %q must be normalized (expected %q)", a.Symbol, norm)
		}
		if _, exists := assetsMap[a.Symbol]; exists {
			return nil, fmt.Errorf("duplicate asset symbol: %s", a.Symbol)
		}
		if !isKnownClass(a.Class) {
			return nil, fmt.Errorf("invalid asset class %q for %s", a.Class, a.Symbol)
		}
		if !isKnownCurrency(a.NativeCurrency) {
			return nil, fmt.Errorf("invalid native currency %q for %s", a.NativeCurrency, a.Symbol)
		}
		if !isKnownSettlement(a.Settlement) {
			return nil, fmt.Errorf("invalid settlement %q for %s", a.Settlement, a.Symbol)
		}
		if math.IsNaN(a.LiquidityScore) || math.IsInf(a.LiquidityScore, 0) || a.LiquidityScore < 0 || a.LiquidityScore > 1 {
			return nil, fmt.Errorf("invalid liquidity score %f for %s", a.LiquidityScore, a.Symbol)
		}

		for factor, beta := range a.Sensitivities {
			if !isKnownFactor(factor) {
				return nil, fmt.Errorf("unknown risk factor %q for %s", factor, a.Symbol)
			}
			if math.IsNaN(beta) || math.IsInf(beta, 0) || beta < -5 || beta > 5 {
				return nil, fmt.Errorf("beta %f for factor %s on %s is out of range [-5, 5]", beta, factor, a.Symbol)
			}
		}

		if a.NativeCurrency == domain.USD {
			if beta, ok := a.Sensitivities[domain.FactorFXCCL]; ok && beta != 0 {
				return nil, fmt.Errorf("USD-native asset %s must have FX_CCL sensitivity equal to 0, got %f", a.Symbol, beta)
			}
		}

		a.Resolution = domain.ResolvedCatalog
		assetsMap[a.Symbol] = a
	}

	seenScenarios := make(map[string]bool, len(sf.Scenarios))
	for _, s := range sf.Scenarios {
		if s.ID == "" {
			return nil, errors.New("scenario ID cannot be empty")
		}
		if seenScenarios[s.ID] {
			return nil, fmt.Errorf("duplicate scenario ID: %s", s.ID)
		}
		seenScenarios[s.ID] = true

		if s.Name == "" {
			return nil, fmt.Errorf("scenario %s has empty name", s.ID)
		}

		for factor, shock := range s.Shocks {
			if !isKnownFactor(factor) {
				return nil, fmt.Errorf("scenario %s has unknown risk factor %q", s.ID, factor)
			}
			if math.IsNaN(shock) || math.IsInf(shock, 0) || shock <= -1 {
				return nil, fmt.Errorf("scenario %s shock for %s (%f) must be finite and > -1", s.ID, factor, shock)
			}
		}
	}

	seenAntidotes := make(map[string]bool, len(df.Antidotes))
	for _, ant := range df.Antidotes {
		if ant.Symbol == "" {
			return nil, errors.New("antidote symbol cannot be empty")
		}
		if seenAntidotes[ant.Symbol] {
			return nil, fmt.Errorf("duplicate antidote symbol: %s", ant.Symbol)
		}
		seenAntidotes[ant.Symbol] = true

		asset, ok := assetsMap[ant.Symbol]
		if !ok {
			return nil, fmt.Errorf("antidote %s is not present in assets catalog", ant.Symbol)
		}
		if !asset.IsAntidote {
			return nil, fmt.Errorf("antidote %s has is_antidote: false in assets catalog", ant.Symbol)
		}
		if asset.Class == domain.ClassCash {
			return nil, fmt.Errorf("antidote %s has class CASH", ant.Symbol)
		}
		if len(ant.Hedges) == 0 {
			return nil, fmt.Errorf("antidote %s has no hedge factors", ant.Symbol)
		}
		for _, f := range ant.Hedges {
			if !isKnownFactor(f) {
				return nil, fmt.Errorf("antidote %s has unknown hedge factor %q", ant.Symbol, f)
			}
		}
		if math.IsNaN(ant.MinLiquidityScore) || math.IsInf(ant.MinLiquidityScore, 0) || ant.MinLiquidityScore < 0 || ant.MinLiquidityScore > 1 {
			return nil, fmt.Errorf("antidote %s has invalid min liquidity score %f", ant.Symbol, ant.MinLiquidityScore)
		}
		if asset.LiquidityScore < ant.MinLiquidityScore {
			return nil, fmt.Errorf("antidote %s has liquidity score %.2f below its minimum %.2f", ant.Symbol, asset.LiquidityScore, ant.MinLiquidityScore)
		}
	}

	return &Catalog{
		assets:    assetsMap,
		scenarios: sf.Scenarios,
		antidotes: df.Antidotes,
	}, nil
}

func cloneSensitivities(m map[domain.RiskFactor]float64) map[domain.RiskFactor]float64 {
	if m == nil {
		return make(map[domain.RiskFactor]float64)
	}
	cp := make(map[domain.RiskFactor]float64, len(m))
	for k, v := range m {
		cp[k] = v
	}
	return cp
}

// Resolve classifies a normalized symbol. It never fails: unknown symbols
// resolve to an UNKNOWN profile with Resolution "fallback".
func (c *Catalog) Resolve(symbol string) domain.AssetProfile {
	norm := domain.NormalizeSymbol(symbol)

	// Level 1: Exact match in the catalog.
	if p, ok := c.assets[norm]; ok {
		p.Sensitivities = cloneSensitivities(p.Sensitivities)
		p.Resolution = domain.ResolvedCatalog
		return p
	}

	// Level 2: Heuristics (first match wins).
	// Heuristic A: LECAP symbol matching ^S\d{2}[A-Z]\d$
	if lecapPattern.MatchString(norm) {
		return domain.AssetProfile{
			Symbol:         norm,
			Name:           fmt.Sprintf("LECAP %s", norm),
			Class:          domain.ClassLecapARS,
			NativeCurrency: domain.ARS,
			Settlement:     domain.Settle24H,
			LiquidityScore: lecapLiquidity,
			Sensitivities: map[domain.RiskFactor]float64{
				domain.FactorFXCCL:    0,
				domain.FactorARSRates: lecapRatesBeta,
			},
			IsAntidote: false,
			Resolution: domain.ResolvedHeuristic,
		}
	}

	// Heuristic B: Trailing D or C on a symbol whose base is in the catalog.
	if len(norm) > 1 && (strings.HasSuffix(norm, "D") || strings.HasSuffix(norm, "C")) {
		base := norm[:len(norm)-1]
		if baseProfile, ok := c.assets[base]; ok {
			p := baseProfile
			p.Symbol = norm
			p.Name = fmt.Sprintf("%s (%s)", baseProfile.Name, string(norm[len(norm)-1]))
			p.NativeCurrency = domain.USD
			p.Sensitivities = cloneSensitivities(baseProfile.Sensitivities)
			p.Sensitivities[domain.FactorFXCCL] = 0
			p.IsAntidote = false
			p.Resolution = domain.ResolvedHeuristic
			return p
		}
	}

	// Heuristic C: FCI prefix is MONEY_MARKET_ARS.
	if strings.HasPrefix(norm, "FCI") {
		return domain.AssetProfile{
			Symbol:         norm,
			Name:           fmt.Sprintf("FCI %s", norm),
			Class:          domain.ClassMoneyMarket,
			NativeCurrency: domain.ARS,
			Settlement:     domain.SettleCI,
			LiquidityScore: moneyMarketLiquidity,
			Sensitivities: map[domain.RiskFactor]float64{
				domain.FactorFXCCL:    0,
				domain.FactorARSRates: moneyMarketRatesBeta,
			},
			IsAntidote: false,
			Resolution: domain.ResolvedHeuristic,
		}
	}

	// Level 3: Fallback (class UNKNOWN, neutral profile).
	return domain.AssetProfile{
		Symbol:         norm,
		Name:           norm,
		Class:          domain.ClassUnknown,
		NativeCurrency: domain.USD,
		Settlement:     domain.Settle24H,
		LiquidityScore: fallbackLiquidity,
		Sensitivities:  make(map[domain.RiskFactor]float64),
		IsAntidote:     false,
		Resolution:     domain.ResolvedFallback,
	}
}

// Scenarios returns the scenarios in file order.
func (c *Catalog) Scenarios() []domain.Scenario {
	scenarios := make([]domain.Scenario, len(c.scenarios))
	for i, s := range c.scenarios {
		scenarios[i] = s
		scenarios[i].Shocks = cloneSensitivities(s.Shocks)
	}
	return scenarios
}

// Antidotes returns the curated hedge universe in file order.
func (c *Catalog) Antidotes() []domain.AntidoteDef {
	antidotes := make([]domain.AntidoteDef, len(c.antidotes))
	for i, a := range c.antidotes {
		antidotes[i] = a
		antidotes[i].Hedges = append([]domain.RiskFactor(nil), a.Hedges...)
	}
	return antidotes
}
