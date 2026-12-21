package fit

import (
	"errors"
	"fmt"

	"github.com/tizianno/chaos-iol/tools/calibrate/estimate"
)

const (
	// MinWeeks is the smallest sample that can be split 70/30 and still leave a
	// first inner training block large enough for the regressors in use.
	MinWeeks = 52
	// innerFolds is the number of walk-forward validation blocks inside the
	// training part.
	innerFolds = 3
	// tieTolerance is the relative gap under which two penalties count as tied,
	// and the lower one wins. It keeps rounding noise from choosing a penalty.
	tieTolerance = 1e-9
)

// ErrTooFewWeeks means the sample is shorter than MinWeeks.
var ErrTooFewWeeks = errors.New("too few weeks to calibrate")

// Lambdas returns the penalties that are tried, in increasing order. The ridge
// of the estimate package is normalized by the number of observations, so the
// same penalty means the same shrinkage in a 5, 3 or 2 year window.
func Lambdas() []float64 {
	return []float64{0, 0.01, 0.05, 0.1, 0.5, 1, 5}
}

// Candidate is one penalty and how it did in the inner validation.
type Candidate struct {
	Lambda float64
	// MSE is the mean squared error over the walk-forward validation blocks.
	MSE float64
	// Fitted is false when the regression could not be solved for this penalty,
	// for example two regressors that move together with a penalty of 0.
	Fitted bool
}

// Result is the calibration of one asset on one sample.
type Result struct {
	// Lambda is the chosen penalty.
	Lambda     float64
	Candidates []Candidate
	// Train is the fit on the first 70% of the weeks. Its R2 is in-sample.
	Train estimate.Fit
	// OutOfSampleR2 is the R2 of Train on the last 30% of the weeks, which no
	// choice has used. It can be negative.
	OutOfSampleR2 float64
	// Final is the fit on every week with the chosen penalty. Its betas are the
	// ones proposed.
	Final               estimate.Fit
	NTrain, NTest       int
	FirstWeek, LastWeek int
}

// Run calibrates one sample.
//
// The penalty is chosen with walk-forward validation inside the first 70% of
// the weeks: the training window grows and each block is scored on the weeks
// right after it, so a fit never sees a later week than the ones it is scored
// on. The last 30% is used once, to score the chosen fit. The regressors are
// standardized by the ridge with the statistics of the weeks it is fitted on.
func Run(s Sample) (Result, error) {
	if err := s.validate(); err != nil {
		return Result{}, err
	}
	n := len(s.Y)
	if n < MinWeeks {
		return Result{}, fmt.Errorf("%d weeks, need at least %d: %w", n, MinWeeks, ErrTooFewWeeks)
	}
	nTrain := n * 7 / 10
	lambdas := Lambdas()
	candidates := make([]Candidate, len(lambdas))
	for i, lambda := range lambdas {
		mse, err := validationMSE(s, nTrain, lambda)
		candidates[i] = Candidate{Lambda: lambda, MSE: mse, Fitted: err == nil}
	}
	best, ok := pickLowest(candidates)
	if !ok {
		return Result{}, errors.New("no penalty gave a solvable regression; check the regressors")
	}
	lambda := candidates[best].Lambda

	train, err := estimate.Ridge(s.Y[:nTrain], s.X[:nTrain], lambda)
	if err != nil {
		return Result{}, fmt.Errorf("fit on the training weeks: %w", err)
	}
	oos, err := train.RSquared(s.Y[nTrain:], s.X[nTrain:])
	if err != nil {
		return Result{}, fmt.Errorf("out-of-sample R2: %w", err)
	}
	final, err := estimate.Ridge(s.Y, s.X, lambda)
	if err != nil {
		return Result{}, fmt.Errorf("fit on all weeks: %w", err)
	}
	return Result{
		Lambda:        lambda,
		Candidates:    candidates,
		Train:         train,
		OutOfSampleR2: oos,
		Final:         final,
		NTrain:        nTrain,
		NTest:         n - nTrain,
		FirstWeek:     s.Weeks[0],
		LastWeek:      s.Weeks[n-1],
	}, nil
}

// validationMSE scores a penalty by walk-forward validation on the first
// nTrain weeks. The first half is the smallest training window, and the other
// half is cut into innerFolds consecutive blocks.
func validationMSE(s Sample, nTrain int, lambda float64) (float64, error) {
	first := nTrain / 2
	rest := nTrain - first
	var sse float64
	var count int
	for f := 0; f < innerFolds; f++ {
		start := first + rest*f/innerFolds
		end := first + rest*(f+1)/innerFolds
		model, err := estimate.Ridge(s.Y[:start], s.X[:start], lambda)
		if err != nil {
			return 0, err
		}
		for i := start; i < end; i++ {
			resid := s.Y[i] - model.Predict(s.X[i])
			sse += resid * resid
		}
		count += end - start
	}
	return sse / float64(count), nil
}

// pickLowest returns the candidate with the lowest error. Candidates come in
// increasing penalty, and a later one must beat the best by more than the tie
// tolerance, so a tie goes to the lower penalty.
func pickLowest(candidates []Candidate) (int, bool) {
	best := -1
	for i, c := range candidates {
		if !c.Fitted {
			continue
		}
		if best < 0 || c.MSE < candidates[best].MSE*(1-tieTolerance) {
			best = i
		}
	}
	return best, best >= 0
}

// WindowResult is a calibration over the last Years years, or the reason it
// could not be done.
type WindowResult struct {
	Years  int
	Result Result
	Err    error
}

// ByWindow runs Run on the last years of the sample, in the order given. A
// window that fails keeps its error and does not stop the others, because a
// short window failing is itself a finding for the report.
func ByWindow(s Sample, years []int) []WindowResult {
	out := make([]WindowResult, len(years))
	for i, y := range years {
		res, err := Run(s.LastYears(y))
		out[i] = WindowResult{Years: y, Result: res, Err: err}
	}
	return out
}
