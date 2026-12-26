package catalog

import (
	"math"
	"strings"
	"testing"

	"github.com/tizianno/chaos-iol/internal/domain"
)

const epsilon = 1e-9

func TestLoad_RealEmbeddedFiles(t *testing.T) {
	c, err := Load()
	if err != nil {
		t.Fatalf("Load() failed: %v", err)
	}

	scenarios := c.Scenarios()
	if len(scenarios) != 6 {
		t.Fatalf("expected 6 scenarios, got %d", len(scenarios))
	}

	antidotes := c.Antidotes()
	if len(antidotes) != 8 {
		t.Fatalf("expected 8 antidotes, got %d", len(antidotes))
	}

	// Verify GLD math by hand in us_tech_crash and global_stagflation
	gld := c.Resolve("GLD")
	if gld.Resolution != domain.ResolvedCatalog {
		t.Fatalf("GLD resolution = %v, want %v", gld.Resolution, domain.ResolvedCatalog)
	}

	calcReturn := func(profile domain.AssetProfile, s domain.Scenario) float64 {
		var ret float64
		for factor, beta := range profile.Sensitivities {
			if shock, ok := s.Shocks[factor]; ok {
				ret += beta * shock
			}
		}
		return ret
	}

	scenarioMap := make(map[string]domain.Scenario, len(scenarios))
	for _, s := range scenarios {
		scenarioMap[s.ID] = s
	}

	// GLD in us_tech_crash: 0.2 * 0.03 + 0.05 * (-0.09) = 0.006 - 0.0045 = +0.0015
	techCrash, ok := scenarioMap["us_tech_crash"]
	if !ok {
		t.Fatal("scenario us_tech_crash not found")
	}
	retTechCrash := calcReturn(gld, techCrash)
	if math.Abs(retTechCrash-0.0015) > epsilon {
		t.Errorf("GLD return in us_tech_crash = %v; want +0.0015", retTechCrash)
	}

	// GLD in global_stagflation: 0.2 * 0.12 + 0.05 * (-0.14) = 0.024 - 0.007 = +0.017
	stagflation, ok := scenarioMap["global_stagflation"]
	if !ok {
		t.Fatal("scenario global_stagflation not found")
	}
	retStagflation := calcReturn(gld, stagflation)
	if math.Abs(retStagflation-0.017) > epsilon {
		t.Errorf("GLD return in global_stagflation = %v; want +0.017", retStagflation)
	}
}

func TestResolve_ThreeLevels(t *testing.T) {
	c, err := Load()
	if err != nil {
		t.Fatalf("Load() failed: %v", err)
	}

	tests := []struct {
		name           string
		symbol         string
		wantClass      domain.AssetClass
		wantCurrency   domain.Currency
		wantResolution domain.Resolution
		checkBeta      func(t *testing.T, p domain.AssetProfile)
	}{
		// Level 1: Catalog exact matches
		{
			name:           "exact catalog CEDEAR",
			symbol:         "NVDA",
			wantClass:      domain.ClassCEDEAR,
			wantCurrency:   domain.USD,
			wantResolution: domain.ResolvedCatalog,
			checkBeta: func(t *testing.T, p domain.AssetProfile) {
				if p.Sensitivities[domain.FactorUSTech] != 1.45 {
					t.Errorf("NVDA US_TECH beta = %v, want 1.45", p.Sensitivities[domain.FactorUSTech])
				}
			},
		},
		{
			name:           "exact catalog with settlement suffix",
			symbol:         "NVDA-24H",
			wantClass:      domain.ClassCEDEAR,
			wantCurrency:   domain.USD,
			wantResolution: domain.ResolvedCatalog,
		},
		{
			name:           "exact catalog SOVEREIGN_USD ARS ticker",
			symbol:         "AL30",
			wantClass:      domain.ClassSovereignUSD,
			wantCurrency:   domain.USD,
			wantResolution: domain.ResolvedCatalog,
		},
		{
			name:           "exact catalog SOVEREIGN_USD species D",
			symbol:         "AL30D",
			wantClass:      domain.ClassSovereignUSD,
			wantCurrency:   domain.USD,
			wantResolution: domain.ResolvedCatalog,
		},
		{
			name:           "exact catalog cash USD",
			symbol:         "CASH_USD",
			wantClass:      domain.ClassCash,
			wantCurrency:   domain.USD,
			wantResolution: domain.ResolvedCatalog,
		},
		{
			name:           "exact catalog cash ARS",
			symbol:         "CASH_ARS",
			wantClass:      domain.ClassCash,
			wantCurrency:   domain.ARS,
			wantResolution: domain.ResolvedCatalog,
		},

		// Level 2: Heuristic A (LECAP pattern ^S\d{2}[A-Z]\d$)
		{
			name:           "heuristic LECAP S31O5",
			symbol:         "S31O5",
			wantClass:      domain.ClassLecapARS,
			wantCurrency:   domain.ARS,
			wantResolution: domain.ResolvedHeuristic,
			checkBeta: func(t *testing.T, p domain.AssetProfile) {
				if p.Sensitivities[domain.FactorARSRates] != 0.85 {
					t.Errorf("LECAP ARS_RATES beta = %v, want 0.85", p.Sensitivities[domain.FactorARSRates])
				}
				if p.Sensitivities[domain.FactorFXCCL] != 0 {
					t.Errorf("LECAP FX_CCL beta = %v, want 0", p.Sensitivities[domain.FactorFXCCL])
				}
			},
		},
		{
			name:           "heuristic LECAP S14N5 with suffix",
			symbol:         "S14N5-24H",
			wantClass:      domain.ClassLecapARS,
			wantCurrency:   domain.ARS,
			wantResolution: domain.ResolvedHeuristic,
		},

		// Level 2: Heuristic B (trailing D or C on catalog base)
		{
			name:           "heuristic species D on CEDEAR base",
			symbol:         "MELID",
			wantClass:      domain.ClassCEDEAR,
			wantCurrency:   domain.USD,
			wantResolution: domain.ResolvedHeuristic,
			checkBeta: func(t *testing.T, p domain.AssetProfile) {
				if p.Sensitivities[domain.FactorFXCCL] != 0 {
					t.Errorf("MELID FX_CCL = %v, want 0", p.Sensitivities[domain.FactorFXCCL])
				}
				if p.Sensitivities[domain.FactorUSTech] != 0.75 {
					t.Errorf("MELID US_TECH = %v, want 0.75", p.Sensitivities[domain.FactorUSTech])
				}
			},
		},
		{
			// Bug it catches: IOL names the Alphabet dollar species GOGLD,
			// so the base is GOGL and not GOOGL. Without the GOGL entry the
			// holding fell to the fallback profile and its tech risk vanished.
			name:           "heuristic species D on the IOL Alphabet base GOGLD",
			symbol:         "GOGLD",
			wantClass:      domain.ClassCEDEAR,
			wantCurrency:   domain.USD,
			wantResolution: domain.ResolvedHeuristic,
			checkBeta: func(t *testing.T, p domain.AssetProfile) {
				if p.Sensitivities[domain.FactorFXCCL] != 0 {
					t.Errorf("GOGLD FX_CCL = %v, want 0", p.Sensitivities[domain.FactorFXCCL])
				}
				if p.Sensitivities[domain.FactorUSTech] != 0.79 {
					t.Errorf("GOGLD US_TECH = %v, want 0.79", p.Sensitivities[domain.FactorUSTech])
				}
			},
		},
		{
			name:           "heuristic species C on Equity AR base",
			symbol:         "GGALC",
			wantClass:      domain.ClassEquityAR,
			wantCurrency:   domain.USD,
			wantResolution: domain.ResolvedHeuristic,
			checkBeta: func(t *testing.T, p domain.AssetProfile) {
				if p.Sensitivities[domain.FactorFXCCL] != 0 {
					t.Errorf("GGALC FX_CCL = %v, want 0", p.Sensitivities[domain.FactorFXCCL])
				}
				if p.Sensitivities[domain.FactorARSovereign] != 1.4 {
					t.Errorf("GGALC AR_SOVEREIGN = %v, want 1.4", p.Sensitivities[domain.FactorARSovereign])
				}
			},
		},

		// Level 2: Heuristic C (FCI prefix)
		{
			name:           "heuristic FCI fund",
			symbol:         "FCI_BALANZ_AHORRO",
			wantClass:      domain.ClassMoneyMarket,
			wantCurrency:   domain.ARS,
			wantResolution: domain.ResolvedHeuristic,
			checkBeta: func(t *testing.T, p domain.AssetProfile) {
				if p.Sensitivities[domain.FactorARSRates] != 0.1 {
					t.Errorf("FCI ARS_RATES beta = %v, want 0.1", p.Sensitivities[domain.FactorARSRates])
				}
			},
		},

		// Level 3: Near-miss tickers and unknowns -> Fallback
		{
			name:           "near-miss LECAP S31M (too short)",
			symbol:         "S31M",
			wantClass:      domain.ClassUnknown,
			wantCurrency:   domain.USD,
			wantResolution: domain.ResolvedFallback,
		},
		{
			name:           "near-miss species AL30X (X is not D or C)",
			symbol:         "AL30X",
			wantClass:      domain.ClassUnknown,
			wantCurrency:   domain.USD,
			wantResolution: domain.ResolvedFallback,
		},
		{
			name:           "near-miss FCI (FC missing I)",
			symbol:         "FC_MONEY",
			wantClass:      domain.ClassUnknown,
			wantCurrency:   domain.USD,
			wantResolution: domain.ResolvedFallback,
		},
		{
			name:           "completely unknown ticker",
			symbol:         "RANDOM_TICKER",
			wantClass:      domain.ClassUnknown,
			wantCurrency:   domain.USD,
			wantResolution: domain.ResolvedFallback,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := c.Resolve(tc.symbol)
			if p.Class != tc.wantClass {
				t.Errorf("Resolve(%q).Class = %v; want %v", tc.symbol, p.Class, tc.wantClass)
			}
			if p.NativeCurrency != tc.wantCurrency {
				t.Errorf("Resolve(%q).NativeCurrency = %v; want %v", tc.symbol, p.NativeCurrency, tc.wantCurrency)
			}
			if p.Resolution != tc.wantResolution {
				t.Errorf("Resolve(%q).Resolution = %v; want %v", tc.symbol, p.Resolution, tc.wantResolution)
			}
			if tc.checkBeta != nil {
				tc.checkBeta(t, p)
			}
		})
	}
}

func TestLoad_ValidationErrors(t *testing.T) {
	validAssets := `{
		"version": "1.0.0",
		"reviewed_on": "2026-12-12",
		"source": "test",
		"assets": [
			{
				"symbol": "NVDA",
				"name": "NVIDIA",
				"class": "CEDEAR",
				"native_currency": "USD",
				"settlement": "24H",
				"liquidity_score": 0.98,
				"sensitivities": { "FX_CCL": 0, "US_TECH": 1.45 },
				"is_antidote": false
			},
			{
				"symbol": "SPY",
				"name": "SPY",
				"class": "CEDEAR",
				"native_currency": "USD",
				"settlement": "24H",
				"liquidity_score": 0.98,
				"sensitivities": { "US_BROAD": 1.0 },
				"is_antidote": true
			}
		]
	}`

	validScenarios := `{
		"version": "1.0.0",
		"reviewed_on": "2026-12-12",
		"source": "test",
		"scenarios": [
			{
				"id": "us_tech_crash",
				"name": "US Tech Crash",
				"description": "desc",
				"shocks": { "US_TECH": -0.18 }
			}
		]
	}`

	validAntidotes := `{
		"version": "1.0.0",
		"reviewed_on": "2026-12-12",
		"source": "test",
		"antidotes": [
			{
				"symbol": "SPY",
				"hedges": ["US_TECH"],
				"min_liquidity_score": 0.7
			}
		]
	}`

	tests := []struct {
		name       string
		assets     string
		scenarios  string
		antidotes  string
		wantErrSub string
	}{
		{
			name:       "unknown risk factor in assets",
			assets:     strings.Replace(validAssets, `"US_TECH": 1.45`, `"UNKNOWN_FACTOR": 1.45`, 1),
			scenarios:  validScenarios,
			antidotes:  validAntidotes,
			wantErrSub: "unknown risk factor",
		},
		{
			name:       "beta out of range (> 5)",
			assets:     strings.Replace(validAssets, `"US_TECH": 1.45`, `"US_TECH": 5.5`, 1),
			scenarios:  validScenarios,
			antidotes:  validAntidotes,
			wantErrSub: "out of range [-5, 5]",
		},
		{
			name: "duplicate asset symbol",
			assets: `{
				"version": "1.0.0", "reviewed_on": "2026-12-12", "source": "test",
				"assets": [
					{"symbol": "NVDA", "name": "NVDA 1", "class": "CEDEAR", "native_currency": "USD", "settlement": "24H", "liquidity_score": 0.9, "sensitivities": {}, "is_antidote": false},
					{"symbol": "NVDA", "name": "NVDA 2", "class": "CEDEAR", "native_currency": "USD", "settlement": "24H", "liquidity_score": 0.9, "sensitivities": {}, "is_antidote": false}
				]
			}`,
			scenarios:  validScenarios,
			antidotes:  validAntidotes,
			wantErrSub: "duplicate asset symbol",
		},
		{
			name:       "USD native asset with FX_CCL != 0",
			assets:     strings.Replace(validAssets, `"FX_CCL": 0`, `"FX_CCL": 0.5`, 1),
			scenarios:  validScenarios,
			antidotes:  validAntidotes,
			wantErrSub: "USD-native asset NVDA must have FX_CCL sensitivity equal to 0",
		},
		{
			name:   "duplicate scenario ID",
			assets: validAssets,
			scenarios: `{
				"version": "1.0.0", "reviewed_on": "2026-12-12", "source": "test",
				"scenarios": [
					{"id": "scen1", "name": "S1", "description": "d", "shocks": {"US_TECH": -0.1}},
					{"id": "scen1", "name": "S2", "description": "d", "shocks": {"US_TECH": -0.1}}
				]
			}`,
			antidotes:  validAntidotes,
			wantErrSub: "duplicate scenario ID",
		},
		{
			name:       "scenario shock <= -1",
			assets:     validAssets,
			scenarios:  strings.Replace(validScenarios, `-0.18`, `-1.0`, 1),
			antidotes:  validAntidotes,
			wantErrSub: "must be finite and > -1",
		},
		{
			name:       "antidote not in assets",
			assets:     validAssets,
			scenarios:  validScenarios,
			antidotes:  strings.Replace(validAntidotes, `"symbol": "SPY"`, `"symbol": "UNKNOWN_ANTIDOTE"`, 1),
			wantErrSub: "is not present in assets catalog",
		},
		{
			name:       "antidote has is_antidote false",
			assets:     validAssets,
			scenarios:  validScenarios,
			antidotes:  strings.Replace(validAntidotes, `"symbol": "SPY"`, `"symbol": "NVDA"`, 1),
			wantErrSub: "has is_antidote: false",
		},
		{
			name:       "antidote less liquid than its own minimum",
			assets:     validAssets,
			scenarios:  validScenarios,
			antidotes:  strings.Replace(validAntidotes, `"min_liquidity_score": 0.7`, `"min_liquidity_score": 0.99`, 1),
			wantErrSub: "below its minimum",
		},
		{
			name:       "unknown field rejected by strict decoder",
			assets:     strings.Replace(validAssets, `"is_antidote": false`, `"is_antidote": false, "extra_field": 123`, 1),
			scenarios:  validScenarios,
			antidotes:  validAntidotes,
			wantErrSub: "unknown field",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := loadFromReaders(
				strings.NewReader(tc.assets),
				strings.NewReader(tc.scenarios),
				strings.NewReader(tc.antidotes),
			)
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.wantErrSub)
			}
			if !strings.Contains(err.Error(), tc.wantErrSub) {
				t.Errorf("error = %q; want it to contain %q", err.Error(), tc.wantErrSub)
			}
		})
	}
}
