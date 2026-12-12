package domain

import "github.com/shopspring/decimal"

// ScenarioResult is the outcome of one scenario. Drawdowns are fractions.
type ScenarioResult struct {
	ID          string          `json:"id"`
	Name        string          `json:"name"`
	ImpactUSD   decimal.Decimal `json:"impact_usd"`
	ImpactARS   decimal.Decimal `json:"impact_ars"`
	DrawdownUSD float64         `json:"drawdown_usd"`
	DrawdownARS float64         `json:"drawdown_ars"`
}

// PositionResult is one position inside the attack result.
type PositionResult struct {
	Symbol     string          `json:"symbol"`
	Resolution Resolution      `json:"resolution"`
	ValueUSD   decimal.Decimal `json:"value_usd"`
	ValueARS   decimal.Decimal `json:"value_ars"`
	LossShare  float64         `json:"loss_share"`
	Clamped    bool            `json:"clamped"`
}

// SPOF is the single-point-of-failure diagnosis.
//
// CollapsingSymbols lists the tickers whose largest exposure is the dominant
// factor. It is filled whenever there is a dominant factor, so a healthy
// portfolio has it too. A report or a tool shows it only when
// FalseDiversification is true; otherwise it would tell a healthy portfolio
// that its tickers depend on the same factor.
type SPOF struct {
	DominantFactor       RiskFactor `json:"dominant_factor"`
	HHITicker            float64    `json:"hhi_ticker"`
	HHIFactor            float64    `json:"hhi_factor"`
	FDI                  float64    `json:"fdi"`
	FalseDiversification bool       `json:"false_diversification_detected"`
	CollapsingSymbols    []string   `json:"collapsing_symbols"`
}

// AttackResult is the output of Engine.Run.
type AttackResult struct {
	SchemaVersion   string           `json:"schema_version"`
	FXRateCCL       decimal.Decimal  `json:"fx_rate_ccl"`
	BaseCurrency    Currency         `json:"base_currency"`
	WorstScenarioID string           `json:"worst_scenario_id"`
	Scenarios       []ScenarioResult `json:"scenarios"`
	Positions       []PositionResult `json:"positions"`
	SPOF            SPOF             `json:"spof"`
	Warnings        []string         `json:"warnings"`
	Assumptions     []string         `json:"assumptions"`
}

// Status is the outcome kind of a hedge search.
type Status string

// Hedge search outcomes. None of them is an error.
const (
	StatusProposals        Status = "PROPOSALS"
	StatusNoHedgeNeeded    Status = "NO_HEDGE_NEEDED"
	StatusNoViableAntidote Status = "NO_VIABLE_ANTIDOTE"
)

// SourceKind says what funds a swap.
type SourceKind string

// Funding sources.
const (
	SourceCash     SourceKind = "cash"
	SourcePosition SourceKind = "position"
	SourceNewMoney SourceKind = "new_money"
)

// MatrixRow is one row of the Before vs After table. Drawdowns are fractions.
type MatrixRow struct {
	ScenarioID     string  `json:"scenario_id"`
	DrawdownBefore float64 `json:"drawdown_before"`
	DrawdownAfter  float64 `json:"drawdown_after"`
}

// Proposal is one hedge proposal. It is a proposal, never an order.
//
// For a swap funded by a position, SellQuantity is how many whole units of
// SourceSymbol to sell and SellPriceUsed is the price per unit in USD the
// quantity was sized with. Both are zero for any other source.
type Proposal struct {
	Antidote              string          `json:"antidote"`
	SourceKind            SourceKind      `json:"source_kind"`
	SourceSymbol          string          `json:"source_symbol,omitempty"`
	AmountUSD             decimal.Decimal `json:"amount_usd"`
	AmountARS             decimal.Decimal `json:"amount_ars"`
	EstimatedQuantity     decimal.Decimal `json:"estimated_quantity"`
	SellQuantity          decimal.Decimal `json:"sell_quantity"`
	SellPriceUsed         decimal.Decimal `json:"sell_price_used"`
	ResidualAmount        decimal.Decimal `json:"residual_amount"`
	QuotePriceUsed        decimal.Decimal `json:"quote_price_used"`
	QuantityRequiresQuote bool            `json:"quantity_requires_quote"`
	TargetScenarioID      string          `json:"target_scenario_id"`
	Matrix                []MatrixRow     `json:"matrix"`
	SideEffects           []string        `json:"side_effects"`
	Partial               bool            `json:"partial"`
}

// AntidoteResult is the output of Optimizer.Find.
type AntidoteResult struct {
	SchemaVersion string     `json:"schema_version"`
	Status        Status     `json:"status"`
	Proposals     []Proposal `json:"proposals"`
	Reason        string     `json:"reason,omitempty"`
}

// ReportData is everything the report package renders.
type ReportData struct {
	Attack   AttackResult    `json:"attack"`
	Antidote *AntidoteResult `json:"antidote,omitempty"`
}
