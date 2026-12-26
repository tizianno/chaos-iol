package plan

import (
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/tizianno/chaos-iol/internal/domain"
	"github.com/tizianno/chaos-iol/tools/calibrate/estimate"
)

// BetaLimit is the largest absolute beta the catalog accepts.
const BetaLimit = 5.0

// Betas turns the coefficients of a regression into the betas of the catalog.
//
// A dollar asset keeps its coefficients, and its FX_CCL beta is 0, as the
// catalog requires. An Argentine share was regressed through its ADR, which
// trades in dollars, and the engine wants the pass-through of its peso price.
// The engine gives r_USD = (1 + r_ARS) / (1 + dFX) - 1 with
// r_ARS = r_native + beta_FX * dFX, and for a small dFX that is
// r_USD = r_native + (beta_FX - 1) * dFX. The coefficient on the CCL in the
// dollar regression is therefore gamma = beta_FX - 1, and beta_FX = 1 + gamma.
// This is a first-order approximation, and the report says so.
//
// An Argentine share whose regressors do not include FX_CCL has its pass-through
// fixed at 1: it follows the CCL one for one, and a devaluation alone leaves its
// dollar value where it was.
//
// A beta beyond the catalog limit is cut to it, and its factor is returned in
// clamped so that the report can show it.
func (t Target) Betas(coef map[domain.RiskFactor]float64) (betas map[domain.RiskFactor]float64, clamped []domain.RiskFactor) {
	betas = make(map[domain.RiskFactor]float64, len(coef)+1)
	for _, f := range t.Regressors {
		c := coef[f]
		if f == domain.FactorFXCCL && t.Native == domain.ARS {
			c++ // beta_FX = 1 + gamma
		}
		if c > BetaLimit || c < -BetaLimit {
			clamped = append(clamped, f)
			c = max(-BetaLimit, min(BetaLimit, c))
		}
		betas[f] = c
	}
	if t.Native == domain.ARS && !slices.Contains(t.Regressors, domain.FactorFXCCL) {
		betas[domain.FactorFXCCL] = 1 // fixed pass-through
	}
	if t.Native == domain.USD {
		betas[domain.FactorFXCCL] = 0
	}
	return betas, clamped
}

// RatesBeta is the ARS_RATES beta of a peso fixed-rate asset: its duration over
// the duration of the factor. The factor is the return of a reference short peso
// instrument, so an asset twice as long moves twice as much, and cash, with no
// duration, does not move.
func RatesBeta(assetYears, factorYears float64) (float64, error) {
	if factorYears <= 0 {
		return 0, errors.New("the factor duration must be positive")
	}
	if assetYears < 0 {
		return 0, errors.New("the asset duration must not be negative")
	}
	return assetYears / factorYears, nil
}

// SovereignReturns turns the weekly levels of country risk, in basis points,
// into the weekly return of a sovereign dollar bond: the price falls by the
// modified duration times the rise in the spread. Carry is ignored.
func SovereignReturns(riskLevels map[int]float64, modifiedDurationYears float64) map[int]float64 {
	const basisPointsPerUnit = 10000
	changes := estimate.Changes(riskLevels)
	out := make(map[int]float64, len(changes))
	for week, bps := range changes {
		out[week] = -modifiedDurationYears * bps / basisPointsPerUnit
	}
	return out
}

// LecapMaturity reads the maturity date from a LECAP code such as S29E7: the
// day, a month letter, and the last digit of the year. The year is the first
// one with that digit whose date is not before asOf, because a matured LECAP does not
// trade.
func LecapMaturity(symbol string, asOf time.Time) (time.Time, error) {
	if len(symbol) != 5 || symbol[0] != 'S' {
		return time.Time{}, fmt.Errorf("%q is not a LECAP code", symbol)
	}
	var day int
	if _, err := fmt.Sscanf(symbol[1:3], "%2d", &day); err != nil || symbol[4] < '0' || symbol[4] > '9' {
		return time.Time{}, fmt.Errorf("%q is not a LECAP code", symbol)
	}
	month, ok := lecapMonth(symbol[3])
	if !ok {
		return time.Time{}, fmt.Errorf("%q has an unknown month letter %q", symbol, symbol[3])
	}
	digit := int(symbol[4] - '0')
	year := asOf.Year() - asOf.Year()%10 + digit
	maturity := time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
	if maturity.Day() != day { // time.Date moves February 30 to March 2
		return time.Time{}, fmt.Errorf("%q has day %d, which month %s does not have", symbol, day, month)
	}
	if maturity.Before(asOf) {
		maturity = maturity.AddDate(10, 0, 0)
		if maturity.Day() != day { // February 29 in a year that is not a leap year
			return time.Time{}, fmt.Errorf("%q has day %d, which month %s does not have", symbol, day, month)
		}
	}
	return maturity, nil
}

// lecapMonth maps the month letter of the Argentine fixed-income codes.
func lecapMonth(letter byte) (time.Month, bool) {
	switch letter {
	case 'E':
		return time.January, true
	case 'F':
		return time.February, true
	case 'M':
		return time.March, true
	case 'A':
		return time.April, true
	case 'Y':
		return time.May, true
	case 'J':
		return time.June, true
	case 'L':
		return time.July, true
	case 'G':
		return time.August, true
	case 'S':
		return time.September, true
	case 'O':
		return time.October, true
	case 'N':
		return time.November, true
	case 'D':
		return time.December, true
	default:
		return 0, false
	}
}
