package domain

import (
	"errors"

	"github.com/shopspring/decimal"
)

// ImpliedRate is a CCL rate derived from two bond quotes.
type ImpliedRate struct {
	FXRateCCL decimal.Decimal `json:"fx_rate_ccl"`
	ARSQuote  Quote           `json:"ars_quote"`
	USDQuote  Quote           `json:"usd_quote"`
	Formula   string          `json:"formula"`
	Warnings  []string        `json:"warnings"`
}

// ImpliedCCL divides the peso quote by the dollar-settled quote of the same
// bond. It is built only if IOL's MCP exposes no CCL rate.
func ImpliedCCL(ars, usd Quote) (ImpliedRate, error) {
	return ImpliedRate{}, errors.New("not implemented")
}
