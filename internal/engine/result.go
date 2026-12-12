package engine

import (
	"fmt"

	"github.com/shopspring/decimal"

	"github.com/tizianno/chaos-iol/internal/domain"
)

// moneyPlaces is how many decimals a reported amount keeps. Amounts are
// computed in full precision and rounded only here, where they leave the engine.
const moneyPlaces = 2

// assemble builds the attack result from the ranked outcomes, worst first.
func assemble(b book, ranked []outcome, base domain.Currency) domain.AttackResult {
	if base == "" {
		base = domain.USD
	}
	shares := lossShares(ranked[0], base)

	clamped := make([]bool, len(b.holdings))
	scenarios := make([]domain.ScenarioResult, 0, len(ranked))
	for _, o := range ranked {
		scenarios = append(scenarios, domain.ScenarioResult{
			ID:          o.id,
			Name:        o.name,
			ImpactUSD:   o.impactUSD.Round(moneyPlaces),
			ImpactARS:   o.impactARS.Round(moneyPlaces),
			DrawdownUSD: o.drawdownUSD,
			DrawdownARS: o.drawdownARS,
		})
		for i, c := range o.clamped {
			clamped[i] = clamped[i] || c
		}
	}

	positions := make([]domain.PositionResult, 0, len(b.holdings))
	for i, h := range b.holdings {
		positions = append(positions, domain.PositionResult{
			Symbol:     h.symbol,
			Resolution: h.profile.Resolution,
			ValueUSD:   h.valueUSD.Round(moneyPlaces),
			ValueARS:   h.valueARS.Round(moneyPlaces),
			LossShare:  shares[i],
			Clamped:    clamped[i],
		})
	}

	return domain.AttackResult{
		SchemaVersion:   domain.SchemaVersion,
		FXRateCCL:       b.fx,
		BaseCurrency:    base,
		WorstScenarioID: ranked[0].id,
		Scenarios:       scenarios,
		Positions:       positions,
		SPOF:            b.concentration(),
		Warnings:        warnings(b, clamped),
		Assumptions:     assumptions(b.fx, base),
	}
}

// warnings lists what the user must not take for granted. The coverage notice
// comes first because it qualifies every number. Holdings are sorted by
// symbol, so the rest has a fixed order.
func warnings(b book, clamped []bool) []string {
	out := make([]string, 0)
	if share := UnmeasuredShare(b.lines()); share > UnmeasuredShareMax {
		out = append(out, UnmeasuredNotice(share))
	}
	for i, h := range b.holdings {
		switch h.profile.Resolution {
		case domain.ResolvedFallback:
			out = append(out, fmt.Sprintf("%s is not in the catalog and no naming rule matched: it is treated as having no exposure to any risk factor, so its risk is not measured", h.symbol))
		case domain.ResolvedHeuristic:
			out = append(out, fmt.Sprintf("%s is not in the catalog: its profile comes from a naming rule and is only an approximation", h.symbol))
		}
		if clamped[i] {
			out = append(out, fmt.Sprintf("%s reached the return limit (%v or +%v) in at least one scenario, so its loss or gain was capped", h.symbol, ClampMin, ClampMax))
		}
	}
	return out
}

// assumptions states the conventions behind every number in the result.
func assumptions(fx decimal.Decimal, base domain.Currency) []string {
	return []string{
		"Shocks, betas, and drawdowns are fractions: -0.08 means -8%.",
		"Betas and shocks are calibrated assumptions, not predictions. This is a stress test, not investment advice.",
		fmt.Sprintf("One CCL rate of %s ARS per USD is used for every conversion.", fx.String()),
		fmt.Sprintf("The worst scenario is ranked by its drawdown in %s.", base),
		"Trading fees, taxes, and bid-ask spreads are not modeled.",
	}
}
