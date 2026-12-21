package fit

import (
	"errors"
	"math"
	"reflect"
	"slices"
	"testing"

	"github.com/tizianno/chaos-iol/internal/domain"
	"github.com/tizianno/chaos-iol/tools/calibrate/estimate"
)

const epsilon = 1e-9

// build makes a deterministic sample of n weeks from two factors that are not
// collinear. y receives the week position, x1 and x2.
func build(n int, y func(i int, x1, x2 float64) float64) Sample {
	s := Sample{Weeks: make([]int, n), Y: make([]float64, n), X: make([][]float64, n)}
	for i := 0; i < n; i++ {
		x1 := 0.03 * math.Sin(0.7*float64(i))
		x2 := 0.02 * math.Cos(1.3*float64(i)+0.4)
		s.Weeks[i] = 2000 + i
		s.X[i] = []float64{x1, x2}
		s.Y[i] = y(i, x1, x2)
	}
	return s
}

func noise(i int) float64 { return 0.004 * math.Sin(2.9*float64(i)+1) }

// With no noise the true betas are the best fit, so the penalty must be 0 and
// the fit must give back the numbers that generated the data.
func TestRunRecoversKnownBetas(t *testing.T) {
	t.Parallel()
	s := build(156, func(_ int, x1, x2 float64) float64 { return 0.001 + 2*x1 - 0.5*x2 })
	res, err := Run(s)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Lambda != 0 {
		t.Errorf("Lambda = %v; want 0", res.Lambda)
	}
	for _, f := range []struct {
		name string
		got  []float64
	}{{"Train", res.Train.Beta}, {"Final", res.Final.Beta}} {
		if math.Abs(f.got[0]-2) > epsilon || math.Abs(f.got[1]+0.5) > epsilon {
			t.Errorf("%s.Beta = %v; want [2 -0.5]", f.name, f.got)
		}
	}
	if math.Abs(res.Final.Intercept-0.001) > epsilon {
		t.Errorf("Final.Intercept = %v; want 0.001", res.Final.Intercept)
	}
	if math.Abs(res.OutOfSampleR2-1) > epsilon {
		t.Errorf("OutOfSampleR2 = %v; want 1", res.OutOfSampleR2)
	}
}

func TestRunSplitSizes(t *testing.T) {
	t.Parallel()
	tests := []struct {
		n, train, test int
	}{
		{n: 100, train: 70, test: 30},
		{n: 101, train: 70, test: 31},
		{n: MinWeeks, train: 36, test: 16},
	}
	for _, tt := range tests {
		s := build(tt.n, func(i int, x1, x2 float64) float64 { return x1 - x2 + noise(i) })
		res, err := Run(s)
		if err != nil {
			t.Fatalf("Run(n=%d): %v", tt.n, err)
		}
		if res.NTrain != tt.train || res.NTest != tt.test {
			t.Errorf("Run(n=%d) split = %d/%d; want %d/%d", tt.n, res.NTrain, res.NTest, tt.train, tt.test)
		}
		if res.FirstWeek != 2000 || res.LastWeek != 2000+tt.n-1 {
			t.Errorf("Run(n=%d) weeks = %d..%d", tt.n, res.FirstWeek, res.LastWeek)
		}
	}
}

// Bug it catches: the last 30% leaking into the choice of the penalty or into
// the training fit, which would make the out-of-sample R2 look better than it is.
func TestRunIgnoresTestWeeksWhenFitting(t *testing.T) {
	t.Parallel()
	base := build(150, func(i int, x1, x2 float64) float64 { return 2*x1 - 0.5*x2 + noise(i) })
	changed := build(150, func(i int, x1, x2 float64) float64 {
		y := 2*x1 - 0.5*x2 + noise(i)
		if i >= 150*7/10 {
			y += 0.05 * math.Cos(float64(i))
		}
		return y
	})
	a, err := Run(base)
	if err != nil {
		t.Fatalf("Run(base): %v", err)
	}
	b, err := Run(changed)
	if err != nil {
		t.Fatalf("Run(changed): %v", err)
	}
	if a.Lambda != b.Lambda {
		t.Errorf("Lambda moved with the test weeks: %v vs %v", a.Lambda, b.Lambda)
	}
	if !reflect.DeepEqual(a.Candidates, b.Candidates) {
		t.Errorf("validation errors moved with the test weeks")
	}
	if !reflect.DeepEqual(a.Train, b.Train) {
		t.Errorf("Train fit moved with the test weeks: %+v vs %+v", a.Train, b.Train)
	}
	if a.OutOfSampleR2 == b.OutOfSampleR2 {
		t.Errorf("OutOfSampleR2 did not react to the test weeks: %v", a.OutOfSampleR2)
	}
}

// Bug it catches: scoring the fit on the weeks it was trained on. The sign of
// the relation flips in the last 30%, so a fit that was really scored out of
// sample must do worse than the mean.
func TestRunOutOfSampleR2DetectsABreak(t *testing.T) {
	t.Parallel()
	s := build(100, func(i int, x1, _ float64) float64 {
		if i < 70 {
			return 2 * x1
		}
		return -2 * x1
	})
	res, err := Run(s)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Train.R2 < 0.99 {
		t.Errorf("Train.R2 = %v; want about 1", res.Train.R2)
	}
	// Predicting 2x when the truth is -2x leaves an error of 4x against a
	// spread of 2x, so R2 is about 1 - 16/4 = -3.
	if res.OutOfSampleR2 > -2.5 {
		t.Errorf("OutOfSampleR2 = %v; want about -3", res.OutOfSampleR2)
	}
}

// Bug it catches: stopping at the first penalty that cannot be solved. QQQ and
// SPY can move together, and then the penalty 0 is singular but others are not.
func TestRunSkipsUnsolvablePenalties(t *testing.T) {
	t.Parallel()
	s := build(150, func(i int, x1, _ float64) float64 { return 2*x1 + noise(i) })
	for i := range s.X {
		s.X[i][1] = 3 * s.X[i][0] // exactly collinear
	}
	res, err := Run(s)
	if err != nil {
		t.Fatalf("Run with collinear regressors: %v", err)
	}
	if res.Lambda <= 0 {
		t.Errorf("Lambda = %v; want a positive penalty", res.Lambda)
	}
	if res.Candidates[0].Fitted {
		t.Errorf("penalty 0 reported as fitted on collinear regressors")
	}
}

func TestRunErrors(t *testing.T) {
	t.Parallel()
	f := func(i int, x1, x2 float64) float64 { return x1 - x2 + noise(i) }
	if _, err := Run(build(MinWeeks-1, f)); !errors.Is(err, ErrTooFewWeeks) {
		t.Errorf("Run(too short) error = %v; want ErrTooFewWeeks", err)
	}
	unsorted := build(100, f)
	unsorted.Weeks[10], unsorted.Weeks[11] = unsorted.Weeks[11], unsorted.Weeks[10]
	if _, err := Run(unsorted); err == nil {
		t.Error("Run(weeks out of order) accepted; want an error")
	}
	repeated := build(100, f)
	repeated.Weeks[11] = repeated.Weeks[10]
	if _, err := Run(repeated); err == nil {
		t.Error("Run(repeated week) accepted; want an error")
	}
	bad := build(100, f)
	bad.Y[50] = math.NaN()
	if _, err := Run(bad); err == nil {
		t.Error("Run(NaN in y) accepted; want an error")
	}
	badX := build(100, f)
	badX.X[50][1] = math.Inf(1)
	if _, err := Run(badX); err == nil {
		t.Error("Run(Inf in x) accepted; want an error")
	}
}

func TestRunIsDeterministic(t *testing.T) {
	t.Parallel()
	s := build(156, func(i int, x1, x2 float64) float64 { return 1.2*x1 + 0.3*x2 + noise(i) })
	a, err := Run(s)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	b, err := Run(s)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !reflect.DeepEqual(a, b) {
		t.Errorf("two runs differ: %+v vs %+v", a, b)
	}
}

func TestPickLowest(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		in     []Candidate
		want   int
		wantOK bool
	}{
		{
			name:   "lowest error wins",
			in:     []Candidate{{0, 3, true}, {0.1, 1, true}, {1, 2, true}},
			want:   1,
			wantOK: true,
		},
		{
			name:   "exact tie goes to the lower penalty",
			in:     []Candidate{{0, 1, true}, {0.1, 1, true}},
			want:   0,
			wantOK: true,
		},
		{
			name:   "tie at zero error goes to the lower penalty",
			in:     []Candidate{{0, 0, true}, {0.1, 0, true}},
			want:   0,
			wantOK: true,
		},
		{
			name:   "gap under the tolerance is a tie",
			in:     []Candidate{{0, 1, true}, {0.1, 1 - 1e-12, true}},
			want:   0,
			wantOK: true,
		},
		{
			name:   "gap over the tolerance is a win",
			in:     []Candidate{{0, 1, true}, {0.1, 0.99, true}},
			want:   1,
			wantOK: true,
		},
		{
			name:   "unfitted candidates are skipped",
			in:     []Candidate{{0, 0, false}, {0.1, 5, true}},
			want:   1,
			wantOK: true,
		},
		{
			name:   "nothing fitted",
			in:     []Candidate{{0, 0, false}},
			wantOK: false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, ok := pickLowest(tt.in)
			if ok != tt.wantOK || (ok && got != tt.want) {
				t.Errorf("pickLowest = %d, %v; want %d, %v", got, ok, tt.want, tt.wantOK)
			}
		})
	}
}

func TestLambdasAreIncreasing(t *testing.T) {
	t.Parallel()
	l := Lambdas()
	if !slices.IsSorted(l) || l[0] != 0 {
		t.Errorf("Lambdas() = %v; want increasing and starting at 0", l)
	}
}

func TestLastYears(t *testing.T) {
	t.Parallel()
	s := Sample{}
	for w := 1; w <= 200; w++ {
		s.Weeks = append(s.Weeks, w)
		s.Y = append(s.Y, float64(w))
		s.X = append(s.X, []float64{float64(w)})
	}
	got := s.LastYears(1)
	if len(got.Weeks) != WeeksPerYear || got.Weeks[0] != 149 || got.Weeks[len(got.Weeks)-1] != 200 {
		t.Errorf("LastYears(1) = weeks %d..%d (%d); want 149..200 (52)", got.Weeks[0], got.Weeks[len(got.Weeks)-1], len(got.Weeks))
	}
	if len(got.Y) != len(got.Weeks) || got.Y[0] != 149 || got.X[0][0] != 149 {
		t.Errorf("LastYears(1) misaligned y or x: y0=%v x0=%v", got.Y[0], got.X[0][0])
	}
	if all := s.LastYears(10); len(all.Weeks) != 200 {
		t.Errorf("LastYears(10) kept %d weeks; want 200", len(all.Weeks))
	}

	// A gap shortens the window instead of stretching it back in time.
	gap := Sample{Weeks: []int{10, 11, 150, 151, 200}, Y: make([]float64, 5), X: make([][]float64, 5)}
	if got := gap.LastYears(1); !slices.Equal(got.Weeks, []int{150, 151, 200}) {
		t.Errorf("LastYears(1) with a gap = %v; want [150 151 200]", got.Weeks)
	}
	if got := (Sample{}).LastYears(1); len(got.Weeks) != 0 {
		t.Errorf("LastYears on an empty sample kept %d weeks", len(got.Weeks))
	}
}

func TestByWindow(t *testing.T) {
	t.Parallel()
	s := build(300, func(i int, x1, x2 float64) float64 { return 2*x1 - 0.5*x2 + noise(i) })
	got := ByWindow(s, []int{5, 3, 2, 1})
	wantYears := []int{5, 3, 2, 1}
	for i, w := range got {
		if w.Years != wantYears[i] {
			t.Errorf("ByWindow[%d].Years = %d; want %d", i, w.Years, wantYears[i])
		}
	}
	// 300 weeks hold 5.7 years, so 5, 3 and 2 years fit and 1 year (52 weeks) is the minimum.
	for _, w := range got[:3] {
		if w.Err != nil {
			t.Errorf("window %d years failed: %v", w.Years, w.Err)
		}
	}
	if got[0].Result.NTrain+got[0].Result.NTest != 5*WeeksPerYear {
		t.Errorf("5 year window used %d weeks; want %d", got[0].Result.NTrain+got[0].Result.NTest, 5*WeeksPerYear)
	}
	short := ByWindow(build(60, func(i int, x1, x2 float64) float64 { return x1 + noise(i) + x2 }), []int{2, 1})
	if short[0].Err != nil {
		t.Errorf("2 year window over 60 weeks failed: %v", short[0].Err)
	}
	tiny := ByWindow(build(40, func(i int, x1, x2 float64) float64 { return x1 + noise(i) + x2 }), []int{1, 5})
	for _, w := range tiny {
		if !errors.Is(w.Err, ErrTooFewWeeks) {
			t.Errorf("window %d years over 40 weeks error = %v; want ErrTooFewWeeks", w.Years, w.Err)
		}
	}
}

func TestNewSample(t *testing.T) {
	t.Parallel()
	s, err := NewSample([]int{1, 2, 3}, [][]float64{{0.1, 0.2, 0.3}, {0.4, 0.5, 0.6}, {0.7, 0.8, 0.9}})
	if err != nil {
		t.Fatalf("NewSample: %v", err)
	}
	if !slices.Equal(s.Y, []float64{0.1, 0.4, 0.7}) || !slices.Equal(s.X[1], []float64{0.5, 0.6}) {
		t.Errorf("NewSample split wrongly: y=%v x[1]=%v", s.Y, s.X[1])
	}
	if _, err := NewSample([]int{1}, [][]float64{{0.1}}); err == nil {
		t.Error("NewSample with no regressor accepted; want an error")
	}
	if _, err := NewSample([]int{1, 2}, [][]float64{{0.1, 0.2}}); err == nil {
		t.Error("NewSample with mismatched lengths accepted; want an error")
	}
}

func TestCoefficients(t *testing.T) {
	t.Parallel()
	got, err := Coefficients([]domain.RiskFactor{domain.FactorUSTech, domain.FactorUSBroad}, []float64{1.4, 0.3})
	if err != nil || got[domain.FactorUSTech] != 1.4 || got[domain.FactorUSBroad] != 0.3 {
		t.Errorf("Coefficients = %v, %v; want US_TECH 1.4 and US_BROAD 0.3", got, err)
	}
	if _, err := Coefficients([]domain.RiskFactor{domain.FactorUSTech}, []float64{1, 2}); err == nil {
		t.Error("Coefficients with mismatched lengths accepted; want an error")
	}
}

// Bug it catches: a validation block used to train the fit that is scored on
// it. With 70 training weeks the blocks are weeks 35..45, 46..57 and 58..69.
// The relation is y = 2*x1 up to week 57 and y = -2*x1 after it, so the first
// two blocks have no error and the third has an error of 4*x1 each week.
func TestValidationMSEIsWalkForward(t *testing.T) {
	t.Parallel()
	s := build(100, func(i int, x1, _ float64) float64 {
		if i < 58 {
			return 2 * x1
		}
		return -2 * x1
	})
	var sse float64
	for i := 58; i < 70; i++ {
		sse += 16 * s.X[i][0] * s.X[i][0]
	}
	want := sse / 35 // 11 + 12 + 12 validated weeks
	got, err := validationMSE(s, 70, 0)
	if err != nil {
		t.Fatalf("validationMSE: %v", err)
	}
	if math.Abs(got-want) > epsilon*want {
		t.Errorf("validationMSE = %v; want %v", got, want)
	}
}

// Bug it catches: proposing the betas of the 70% fit, which throws away the
// last 30% of the history.
func TestRunFinalFitUsesEveryWeek(t *testing.T) {
	t.Parallel()
	s := build(150, func(i int, x1, x2 float64) float64 { return 2*x1 - 0.5*x2 + 5*noise(i) })
	res, err := Run(s)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	want, err := estimate.Ridge(s.Y, s.X, res.Lambda)
	if err != nil {
		t.Fatalf("Ridge: %v", err)
	}
	if !reflect.DeepEqual(res.Final, want) {
		t.Errorf("Final = %+v; want the fit on all weeks %+v", res.Final, want)
	}
	if reflect.DeepEqual(res.Final, res.Train) {
		t.Error("Final equals Train; the sample cannot tell them apart")
	}
}
