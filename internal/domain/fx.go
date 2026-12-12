package domain

import (
	"github.com/shopspring/decimal"
)

// impliedCCLPrecision is the number of decimal places of a derived rate.
const impliedCCLPrecision = 4

// ImpliedRate is a CCL rate derived from two bond quotes.
type ImpliedRate struct {
	FXRateCCL decimal.Decimal `json:"fx_rate_ccl"`
	ARSQuote  Quote           `json:"ars_quote"`
	USDQuote  Quote           `json:"usd_quote"`
	Formula   string          `json:"formula"`
	Warnings  []string        `json:"warnings"`
}

// ImpliedCCL divides the peso quote by the dollar quote of the same bond
// settled abroad (AL30 and AL30C). It is built only if IOL's MCP exposes no
// CCL rate. Both prices are raw board prices in the same scale, so the scale
// cancels out and neither one is divided by 100.
func ImpliedCCL(ars, usd Quote) (ImpliedRate, error) {
	arsSymbol := NormalizeSymbol(ars.Symbol)
	usdSymbol := NormalizeSymbol(usd.Symbol)
	if arsSymbol == "" {
		return ImpliedRate{}, &FieldError{Field: "ars_quote.symbol", Value: ars.Symbol, Reason: "must not be empty"}
	}
	switch usdSymbol {
	case arsSymbol + "C":
	case arsSymbol + "D":
		return ImpliedRate{}, &FieldError{Field: "usd_quote.symbol", Value: usdSymbol, Reason: "the D species settles in local dollars (MEP), not CCL; use " + arsSymbol + "C"}
	default:
		return ImpliedRate{}, &FieldError{Field: "usd_quote.symbol", Value: usdSymbol, Reason: "must be the same bond as ars_quote with the C suffix: " + arsSymbol + "C"}
	}
	if ars.Currency != ARS {
		return ImpliedRate{}, &FieldError{Field: "ars_quote.currency", Value: string(ars.Currency), Reason: "must be ARS"}
	}
	if usd.Currency != USD {
		return ImpliedRate{}, &FieldError{Field: "usd_quote.currency", Value: string(usd.Currency), Reason: "must be USD"}
	}
	if err := checkAmount("ars_quote.price", ars.Price, false); err != nil {
		return ImpliedRate{}, err
	}
	if err := checkAmount("usd_quote.price", usd.Price, false); err != nil {
		return ImpliedRate{}, err
	}

	rate := ars.Price.DivRound(usd.Price, impliedCCLPrecision)
	if !rate.IsPositive() {
		return ImpliedRate{}, ErrInvalidFX
	}
	return ImpliedRate{
		FXRateCCL: rate,
		ARSQuote:  Quote{Symbol: arsSymbol, Price: ars.Price, Currency: ARS},
		USDQuote:  Quote{Symbol: usdSymbol, Price: usd.Price, Currency: USD},
		Formula:   "ars_price / usd_price",
		Warnings: []string{
			"implied rate from two bond quotes, not an official rate",
			"depends on both quotes being from the same moment and liquid",
		},
	}, nil
}
