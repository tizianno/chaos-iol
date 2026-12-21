package estimate

import (
	"errors"
	"fmt"
	"math"
)

// Fit is the result of a ridge regression.
type Fit struct {
	Intercept float64
	Beta      []float64
	// R2 is the share of the variance of y that the fit explains in the sample.
	R2 float64
}

// Ridge fits y = intercept + x . beta by least squares with an L2 penalty on
// the standardized regressors. lambda is the penalty weight, in units of the
// variance of a standardized regressor, so one value works for any scale of x.
// With lambda near zero it is ordinary least squares. The intercept is not
// penalized.
//
// The penalty is what keeps two regressors that move together, such as QQQ and
// SPY, from getting large opposite betas: the weight is shared between them.
func Ridge(y []float64, x [][]float64, lambda float64) (Fit, error) {
	n := len(y)
	if n != len(x) {
		return Fit{}, fmt.Errorf("%d observations of y and %d rows of x", n, len(x))
	}
	if lambda < 0 || math.IsNaN(lambda) {
		return Fit{}, errors.New("lambda must not be negative")
	}
	if n == 0 {
		return Fit{}, errors.New("no observations")
	}
	k := len(x[0])
	if k == 0 || n <= k+1 {
		return Fit{}, fmt.Errorf("%d observations are too few for %d regressors", n, k)
	}

	mean, std, err := columnStats(x, k)
	if err != nil {
		return Fit{}, err
	}
	meanY := 0.0
	for _, v := range y {
		meanY += v
	}
	meanY /= float64(n)

	// Normal equations on standardized regressors: (Z'Z/n + lambda I) b = Z'yc/n.
	a := make([][]float64, k)
	rhs := make([]float64, k)
	for i := range a {
		a[i] = make([]float64, k)
	}
	z := make([]float64, k)
	for r := 0; r < n; r++ {
		for j := 0; j < k; j++ {
			z[j] = (x[r][j] - mean[j]) / std[j]
		}
		yc := y[r] - meanY
		for i := 0; i < k; i++ {
			rhs[i] += z[i] * yc / float64(n)
			for j := 0; j < k; j++ {
				a[i][j] += z[i] * z[j] / float64(n)
			}
		}
	}
	for i := 0; i < k; i++ {
		a[i][i] += lambda
	}
	b, err := solve(a, rhs)
	if err != nil {
		return Fit{}, err
	}

	fit := Fit{Beta: make([]float64, k), Intercept: meanY}
	for j := 0; j < k; j++ {
		fit.Beta[j] = b[j] / std[j] // back to the units of the original regressor
		fit.Intercept -= fit.Beta[j] * mean[j]
	}
	r2, err := fit.RSquared(y, x)
	if err != nil {
		return Fit{}, err
	}
	fit.R2 = r2
	return fit, nil
}

// Predict returns the fitted value for one row of regressors.
func (f Fit) Predict(row []float64) float64 {
	v := f.Intercept
	for j, b := range f.Beta {
		v += b * row[j]
	}
	return v
}

// RSquared returns 1 - SSE/SST of the fit on the given observations, with SST
// taken around the mean of y in that same sample. On data the fit has not seen
// it is the out-of-sample R2, and it can be negative when the fit does worse
// than the mean.
func (f Fit) RSquared(y []float64, x [][]float64) (float64, error) {
	if len(y) != len(x) || len(y) == 0 {
		return 0, fmt.Errorf("%d observations of y and %d rows of x", len(y), len(x))
	}
	meanY := 0.0
	for _, v := range y {
		meanY += v
	}
	meanY /= float64(len(y))
	var sse, sst float64
	for i, row := range x {
		resid := y[i] - f.Predict(row)
		sse += resid * resid
		sst += (y[i] - meanY) * (y[i] - meanY)
	}
	if sst == 0 {
		return 0, errors.New("y is constant, so R2 is undefined")
	}
	return 1 - sse/sst, nil
}

// columnStats returns the mean and the standard deviation of each column. A
// column that does not vary cannot be standardized, and it carries no signal.
func columnStats(x [][]float64, k int) (mean, std []float64, err error) {
	n := float64(len(x))
	mean, std = make([]float64, k), make([]float64, k)
	for r, row := range x {
		if len(row) != k {
			return nil, nil, fmt.Errorf("row %d has %d regressors; want %d", r, len(row), k)
		}
		for j, v := range row {
			mean[j] += v / n
		}
	}
	for _, row := range x {
		for j, v := range row {
			std[j] += (v - mean[j]) * (v - mean[j]) / n
		}
	}
	for j := range std {
		std[j] = math.Sqrt(std[j])
		// A constant column has a standard deviation of about 1e-16, not exactly
		// 0, because the mean carries rounding error. Dividing by it would turn
		// that noise into a huge regressor.
		if std[j] <= 1e-12*math.Max(1, math.Abs(mean[j])) {
			return nil, nil, fmt.Errorf("regressor %d is constant", j)
		}
	}
	return mean, std, nil
}

// solve solves a x = b by Gaussian elimination with partial pivoting. It
// changes a and b.
func solve(a [][]float64, b []float64) ([]float64, error) {
	k := len(b)
	for col := 0; col < k; col++ {
		pivot := col
		for r := col + 1; r < k; r++ {
			if math.Abs(a[r][col]) > math.Abs(a[pivot][col]) {
				pivot = r
			}
		}
		if math.Abs(a[pivot][col]) < 1e-12 {
			return nil, errors.New("the regressors are linearly dependent; raise lambda")
		}
		a[col], a[pivot] = a[pivot], a[col]
		b[col], b[pivot] = b[pivot], b[col]
		for r := col + 1; r < k; r++ {
			f := a[r][col] / a[col][col]
			for c := col; c < k; c++ {
				a[r][c] -= f * a[col][c]
			}
			b[r] -= f * b[col]
		}
	}
	out := make([]float64, k)
	for r := k - 1; r >= 0; r-- {
		sum := b[r]
		for c := r + 1; c < k; c++ {
			sum -= a[r][c] * out[c]
		}
		out[r] = sum / a[r][r]
	}
	return out, nil
}
