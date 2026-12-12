// Package fixtures holds synthetic portfolios for offline runs and tests.
// Nothing here comes from a real account.
package fixtures

import (
	"github.com/shopspring/decimal"
	"github.com/tizianno/chaos-iol/internal/domain"
)

var defaultFXRateCCL = decimal.RequireFromString("1762.00")

var fixtureNames = []string{
	"tech-heavy",
	"ars-heavy",
	"balanced",
	"unknown-ticker",
}

// Names lists the available fixtures in a fixed order.
func Names() []string {
	return append([]string(nil), fixtureNames...)
}

// Get returns a fixture by name.
func Get(name string) (domain.RawPortfolio, bool) {
	switch name {
	case "tech-heavy":
		return domain.RawPortfolio{
			Positions: []domain.Position{
				{
					Symbol:      "NVDA",
					Quantity:    decimal.RequireFromString("10"),
					MarketValue: decimal.RequireFromString("2000.00"),
					Currency:    domain.USD,
				},
				{
					Symbol:      "AAPL",
					Quantity:    decimal.RequireFromString("10"),
					MarketValue: decimal.RequireFromString("1800.00"),
					Currency:    domain.USD,
				},
				{
					Symbol:      "MSFT",
					Quantity:    decimal.RequireFromString("5"),
					MarketValue: decimal.RequireFromString("1800.00"),
					Currency:    domain.USD,
				},
				{
					Symbol:      "AMZN",
					Quantity:    decimal.RequireFromString("10"),
					MarketValue: decimal.RequireFromString("1500.00"),
					Currency:    domain.USD,
				},
				{
					Symbol:      "GOOGL",
					Quantity:    decimal.RequireFromString("8"),
					MarketValue: decimal.RequireFromString("1200.00"),
					Currency:    domain.USD,
				},
				{
					Symbol:      "META",
					Quantity:    decimal.RequireFromString("3"),
					MarketValue: decimal.RequireFromString("1200.00"),
					Currency:    domain.USD,
				},
			},
			CashARS:   decimal.Zero,
			CashUSD:   decimal.RequireFromString("500.00"),
			FXRateCCL: defaultFXRateCCL,
		}, true

	case "ars-heavy":
		return domain.RawPortfolio{
			Positions: []domain.Position{
				{
					Symbol:      "GGAL",
					Quantity:    decimal.RequireFromString("1000"),
					MarketValue: decimal.RequireFromString("5000000.00"),
					Currency:    domain.ARS,
				},
				{
					Symbol:      "YPFD",
					Quantity:    decimal.RequireFromString("200"),
					MarketValue: decimal.RequireFromString("6000000.00"),
					Currency:    domain.ARS,
				},
				{
					Symbol:      "PAMP",
					Quantity:    decimal.RequireFromString("800"),
					MarketValue: decimal.RequireFromString("4000000.00"),
					Currency:    domain.ARS,
				},
				{
					Symbol:      "AL30",
					Quantity:    decimal.RequireFromString("5000"),
					MarketValue: decimal.RequireFromString("3500000.00"),
					Currency:    domain.ARS,
				},
				{
					Symbol:      "S29E7",
					Quantity:    decimal.RequireFromString("10000"),
					MarketValue: decimal.RequireFromString("1500000.00"),
					Currency:    domain.ARS,
				},
			},
			CashARS:   decimal.RequireFromString("1000000.00"),
			CashUSD:   decimal.RequireFromString("100.00"),
			FXRateCCL: defaultFXRateCCL,
		}, true

	case "balanced":
		return domain.RawPortfolio{
			Positions: []domain.Position{
				{
					Symbol:      "SPY",
					Quantity:    decimal.RequireFromString("10"),
					MarketValue: decimal.RequireFromString("3000.00"),
					Currency:    domain.USD,
				},
				{
					Symbol:      "GLD",
					Quantity:    decimal.RequireFromString("15"),
					MarketValue: decimal.RequireFromString("2500.00"),
					Currency:    domain.USD,
				},
				{
					Symbol:      "KO",
					Quantity:    decimal.RequireFromString("30"),
					MarketValue: decimal.RequireFromString("2000.00"),
					Currency:    domain.USD,
				},
				{
					Symbol:      "GGAL",
					Quantity:    decimal.RequireFromString("500"),
					MarketValue: decimal.RequireFromString("2500000.00"),
					Currency:    domain.ARS,
				},
				{
					Symbol:      "AL30",
					Quantity:    decimal.RequireFromString("2000"),
					MarketValue: decimal.RequireFromString("1500000.00"),
					Currency:    domain.ARS,
				},
			},
			CashARS:   decimal.RequireFromString("500000.00"),
			CashUSD:   decimal.RequireFromString("1000.00"),
			FXRateCCL: defaultFXRateCCL,
		}, true

	case "unknown-ticker":
		return domain.RawPortfolio{
			Positions: []domain.Position{
				{
					Symbol:      "NVDA",
					Quantity:    decimal.RequireFromString("10"),
					MarketValue: decimal.RequireFromString("2000.00"),
					Currency:    domain.USD,
				},
				{
					Symbol:      "SPY",
					Quantity:    decimal.RequireFromString("10"),
					MarketValue: decimal.RequireFromString("3000.00"),
					Currency:    domain.USD,
				},
				{
					Symbol:      "MYTECH",
					Quantity:    decimal.RequireFromString("100"),
					MarketValue: decimal.RequireFromString("1500.00"),
					Currency:    domain.USD,
				},
			},
			CashARS:   decimal.Zero,
			CashUSD:   decimal.RequireFromString("500.00"),
			FXRateCCL: defaultFXRateCCL,
		}, true

	default:
		return domain.RawPortfolio{}, false
	}
}
