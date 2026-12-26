// Package domain holds the types, enums, typed errors, and boundary checks
// shared by every other package. It imports nothing project-local.
package domain

// Currency is an ISO-like currency code used on the wire.
type Currency string

// Supported currencies.
const (
	ARS Currency = "ARS"
	USD Currency = "USD"
)

// RiskFactor is a macro or market variable that scenarios shock.
type RiskFactor string

// The six risk factors. There are no others.
const (
	FactorFXCCL       RiskFactor = "FX_CCL"
	FactorARSovereign RiskFactor = "AR_SOVEREIGN"
	FactorUSTech      RiskFactor = "US_TECH"
	FactorUSBroad     RiskFactor = "US_BROAD"
	FactorARSRates    RiskFactor = "ARS_RATES"
	FactorCommodities RiskFactor = "COMMODITIES"
)

// AllFactors lists the factors in the fixed order used for every sum.
var AllFactors = []RiskFactor{
	FactorARSRates, FactorARSovereign, FactorCommodities,
	FactorFXCCL, FactorUSBroad, FactorUSTech,
}

// AssetClass is the resolver's classification of an instrument.
type AssetClass string

// Asset classes.
const (
	ClassCEDEAR       AssetClass = "CEDEAR"
	ClassEquityAR     AssetClass = "EQUITY_AR"
	ClassSovereignUSD AssetClass = "SOVEREIGN_USD"
	ClassCorpBondUSD  AssetClass = "CORP_BOND_USD"
	ClassLecapARS     AssetClass = "LECAP_ARS"
	ClassMoneyMarket  AssetClass = "MONEY_MARKET_ARS"
	ClassCash         AssetClass = "CASH"
	ClassUnknown      AssetClass = "UNKNOWN"
)

// Settlement is the settlement term of an instrument. It is metadata only.
type Settlement string

// Settlement terms.
const (
	SettleCI  Settlement = "CI"
	Settle24H Settlement = "24H"
	Settle48H Settlement = "48H"
)

// Resolution records which resolver level classified an asset.
type Resolution string

// Resolver levels.
const (
	ResolvedCatalog   Resolution = "catalog"
	ResolvedHeuristic Resolution = "heuristic"
	ResolvedFallback  Resolution = "fallback"
)

// Mode is the hedge sizing mode.
type Mode string

// Hedge modes.
const (
	ModeCashInjection Mode = "CASH_INJECTION"
	ModeZeroCashSwap  Mode = "ZERO_CASH_SWAP"
)

// Reserved synthetic cash symbols.
const (
	SymbolCashARS = "CASH_ARS"
	SymbolCashUSD = "CASH_USD"
)

// AssetProfile is the economic description of one instrument.
type AssetProfile struct {
	Symbol         string                 `json:"symbol"`
	Name           string                 `json:"name"`
	Class          AssetClass             `json:"class"`
	NativeCurrency Currency               `json:"native_currency"`
	Settlement     Settlement             `json:"settlement"`
	LiquidityScore float64                `json:"liquidity_score"`
	Sensitivities  map[RiskFactor]float64 `json:"sensitivities"`
	IsAntidote     bool                   `json:"is_antidote"`
	Resolution     Resolution             `json:"resolution,omitempty"`
}

// Scenario is a vector of shocks over risk factors. Shocks are fractions.
type Scenario struct {
	ID          string                 `json:"id"`
	Name        string                 `json:"name"`
	Description string                 `json:"description"`
	Rationale   string                 `json:"rationale,omitempty"`
	Shocks      map[RiskFactor]float64 `json:"shocks"`
}

// ScenarioList is the output of the scenario listing. The MCP tool and the
// command line print the same JSON, so they share this type.
type ScenarioList struct {
	SchemaVersion string     `json:"schema_version"`
	Scenarios     []Scenario `json:"scenarios"`
}

// AntidoteDef is one entry of the curated hedge universe.
type AntidoteDef struct {
	Symbol            string       `json:"symbol"`
	Hedges            []RiskFactor `json:"hedges"`
	MinLiquidityScore float64      `json:"min_liquidity_score"`
}
