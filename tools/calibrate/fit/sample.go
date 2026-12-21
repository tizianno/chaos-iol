// Package fit turns an aligned weekly sample into proposed betas: it picks the
// ridge penalty without looking at the final 30% of the weeks, scores the fit on
// those weeks, and repeats the work for other window lengths. It does no I/O.
package fit

import (
	"errors"
	"fmt"
	"math"
	"slices"

	"github.com/tizianno/chaos-iol/internal/domain"
)

// WeeksPerYear converts a window in years into week indexes.
const WeeksPerYear = 52

// Sample is a chronological weekly sample: the asset return Y and the factor
// returns X of the same week sit in the same position.
type Sample struct {
	// Weeks are week indexes (estimate.WeekIndex), strictly increasing.
	Weeks []int
	Y     []float64
	X     [][]float64
}

// NewSample builds a sample from the output of estimate.Align, where column 0
// is the asset and the other columns are the regressors.
func NewSample(weeks []int, rows [][]float64) (Sample, error) {
	if len(weeks) != len(rows) {
		return Sample{}, fmt.Errorf("%d weeks and %d rows", len(weeks), len(rows))
	}
	s := Sample{Weeks: weeks, Y: make([]float64, len(rows)), X: make([][]float64, len(rows))}
	for i, row := range rows {
		if len(row) < 2 {
			return Sample{}, fmt.Errorf("row %d has %d columns; want the asset and at least one regressor", i, len(row))
		}
		s.Y[i] = row[0]
		s.X[i] = row[1:]
	}
	if err := s.validate(); err != nil {
		return Sample{}, err
	}
	return s, nil
}

// validate is the one place that checks a sample, so Run can trust it.
func (s Sample) validate() error {
	if len(s.Weeks) != len(s.Y) || len(s.Y) != len(s.X) {
		return fmt.Errorf("%d weeks, %d y values, %d rows of x", len(s.Weeks), len(s.Y), len(s.X))
	}
	for i := range s.Y {
		if i > 0 && s.Weeks[i] <= s.Weeks[i-1] {
			return fmt.Errorf("week %d is not after week %d", s.Weeks[i], s.Weeks[i-1])
		}
		if math.IsNaN(s.Y[i]) || math.IsInf(s.Y[i], 0) {
			return fmt.Errorf("y of week %d is not finite", s.Weeks[i])
		}
		if len(s.X[i]) != len(s.X[0]) {
			return fmt.Errorf("row of week %d has %d regressors; want %d", s.Weeks[i], len(s.X[i]), len(s.X[0]))
		}
		for _, v := range s.X[i] {
			if math.IsNaN(v) || math.IsInf(v, 0) {
				return fmt.Errorf("a regressor of week %d is not finite", s.Weeks[i])
			}
		}
	}
	return nil
}

// LastYears keeps the weeks of the last given years, counted on the calendar of
// week indexes, so a gap in the data shortens the sample and does not stretch
// the window. The result shares memory with s and must not be changed.
func (s Sample) LastYears(years int) Sample {
	if len(s.Weeks) == 0 {
		return s
	}
	cut := s.Weeks[len(s.Weeks)-1] - years*WeeksPerYear
	start := slices.IndexFunc(s.Weeks, func(w int) bool { return w > cut })
	if start < 0 {
		start = len(s.Weeks)
	}
	return Sample{Weeks: s.Weeks[start:], Y: s.Y[start:], X: s.X[start:]}
}

// Coefficients names the regression coefficients with their factors.
func Coefficients(regressors []domain.RiskFactor, beta []float64) (map[domain.RiskFactor]float64, error) {
	if len(regressors) != len(beta) {
		return nil, errors.New("the number of regressors and of coefficients differ")
	}
	out := make(map[domain.RiskFactor]float64, len(beta))
	for i, f := range regressors {
		out[f] = beta[i]
	}
	return out, nil
}
