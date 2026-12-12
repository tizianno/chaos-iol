package domain

import (
	"fmt"

	"github.com/shopspring/decimal"
)

// SchemaVersion is the version of the JSON output schema.
const SchemaVersion = "1"

// DefaultTargetMaxDrawdown is the drawdown the worst scenario must reach
// when the request does not set one. It is a fraction: -0.08 is -8%.
const DefaultTargetMaxDrawdown = -0.08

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
// list: the search always uses every scenario. A nil MaxBudgetUSD means no
// cap, which is different from a budget of zero.
type AntidoteRequest struct {
	BaseCurrency      Currency         `json:"base_currency,omitempty"`
	Mode              Mode             `json:"mode"`
	TargetMaxDrawdown float64          `json:"target_max_drawdown,omitempty"`
	MaxBudgetUSD      *decimal.Decimal `json:"max_budget_usd,omitempty"`
	Quotes            []Quote          `json:"quotes,omitempty"`
}

// NewAttackRequest validates an attack request and applies its defaults.
func NewAttackRequest(req AttackRequest) (AttackRequest, error) {
	base, err := checkBaseCurrency(req.BaseCurrency)
	if err != nil {
		return AttackRequest{}, err
	}
	if len(req.ScenarioIDs) > MaxScenarios {
		return AttackRequest{}, fmt.Errorf("%w: %d scenario_ids, at most %d", ErrLimitExceeded, len(req.ScenarioIDs), MaxScenarios)
	}
	seen := make(map[string]struct{}, len(req.ScenarioIDs))
	ids := make([]string, 0, len(req.ScenarioIDs))
	for i, id := range req.ScenarioIDs {
		field := fmt.Sprintf("scenario_ids[%d]", i)
		if id == "" {
			return AttackRequest{}, &FieldError{Field: field, Value: id, Reason: "must not be empty"}
		}
		if _, dup := seen[id]; dup {
			return AttackRequest{}, &FieldError{Field: field, Value: id, Reason: "listed twice"}
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	return AttackRequest{ScenarioIDs: ids, BaseCurrency: base}, nil
}

// NewAntidoteRequest validates a hedge request and applies its defaults.
// Quote symbols are returned normalized.
func NewAntidoteRequest(req AntidoteRequest) (AntidoteRequest, error) {
	base, err := checkBaseCurrency(req.BaseCurrency)
	if err != nil {
		return AntidoteRequest{}, err
	}
	if req.Mode != ModeCashInjection && req.Mode != ModeZeroCashSwap {
		return AntidoteRequest{}, &FieldError{Field: "mode", Value: string(req.Mode), Reason: "must be CASH_INJECTION or ZERO_CASH_SWAP"}
	}
	target := req.TargetMaxDrawdown
	if target == 0 {
		target = DefaultTargetMaxDrawdown
	}
	// Written as a negated range so that NaN is rejected too.
	if !(target > -1 && target < 0) {
		return AntidoteRequest{}, &FieldError{Field: "target_max_drawdown", Value: fmt.Sprint(target), Reason: "must be a fraction between -1 and 0, such as -0.08"}
	}
	if req.MaxBudgetUSD != nil {
		if err := checkAmount("max_budget_usd", *req.MaxBudgetUSD, true); err != nil {
			return AntidoteRequest{}, err
		}
	}
	quotes, err := checkQuotes(req.Quotes)
	if err != nil {
		return AntidoteRequest{}, err
	}
	return AntidoteRequest{BaseCurrency: base, Mode: req.Mode, TargetMaxDrawdown: target, MaxBudgetUSD: req.MaxBudgetUSD, Quotes: quotes}, nil
}

// checkBaseCurrency returns the base currency, USD when it is not set.
func checkBaseCurrency(c Currency) (Currency, error) {
	switch c {
	case "", USD:
		return USD, nil
	case ARS:
		return "", &FieldError{Field: "base_currency", Value: string(c), Reason: "not supported yet; use USD"}
	default:
		return "", &FieldError{Field: "base_currency", Value: string(c), Reason: "must be USD"}
	}
}

// checkQuotes validates the quotes and returns them with normalized symbols.
func checkQuotes(quotes []Quote) ([]Quote, error) {
	if len(quotes) > MaxQuotes {
		return nil, fmt.Errorf("%w: %d quotes, at most %d", ErrLimitExceeded, len(quotes), MaxQuotes)
	}
	seen := make(map[string]struct{}, len(quotes))
	out := make([]Quote, 0, len(quotes))
	for i, q := range quotes {
		field := fmt.Sprintf("quotes[%d]", i)
		symbol := NormalizeSymbol(q.Symbol)
		if symbol == "" {
			return nil, &FieldError{Field: field + ".symbol", Value: q.Symbol, Reason: "must not be empty"}
		}
		if _, dup := seen[symbol]; dup {
			return nil, &FieldError{Field: field + ".symbol", Value: symbol, Reason: "duplicate after normalization; send one quote per symbol"}
		}
		seen[symbol] = struct{}{}
		if q.Currency != ARS && q.Currency != USD {
			return nil, &FieldError{Field: field + ".currency", Value: string(q.Currency), Reason: "must be ARS or USD"}
		}
		if err := checkAmount(field+".price", q.Price, false); err != nil {
			return nil, err
		}
		out = append(out, Quote{Symbol: symbol, Price: q.Price, Currency: q.Currency})
	}
	return out, nil
}
