package domain

import "github.com/shopspring/decimal"

// SchemaVersion is the version of the JSON output schema.
const SchemaVersion = "1"

// Quote is the price of 1 unit of a symbol, in the same scale as quantity.
type Quote struct {
	Symbol   string          `json:"symbol"`
	Price    decimal.Decimal `json:"price"`
	Currency Currency        `json:"currency"`
}

// AttackRequest are the parameters of one stress run.
type AttackRequest struct {
	ScenarioIDs  []string `json:"scenario_ids,omitempty"`
	BaseCurrency Currency `json:"base_currency,omitempty"`
}

// AntidoteRequest are the parameters of one hedge search. It has no scenario
// list: the search always uses every scenario.
type AntidoteRequest struct {
	BaseCurrency      Currency        `json:"base_currency,omitempty"`
	Mode              Mode            `json:"mode"`
	TargetMaxDrawdown float64         `json:"target_max_drawdown,omitempty"`
	MaxBudgetUSD      decimal.Decimal `json:"max_budget_usd,omitempty"`
	Quotes            []Quote         `json:"quotes,omitempty"`
}
