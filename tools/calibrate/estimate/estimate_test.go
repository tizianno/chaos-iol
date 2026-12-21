package estimate

import (
	"math"
	"math/rand/v2"
	"slices"
	"testing"
	"time"
)

func day(year int, month time.Month, d int) time.Time {
	return time.Date(year, month, d, 12, 0, 0, 0, time.UTC)
}

// Bug it catches: two days of the same week landing in different weeks, or a
// week that does not follow the previous one at a year boundary.
func TestWeekIndex(t *testing.T) {
	t.Parallel()
	monday := WeekIndex(day(2021, time.January, 4))
	tests := []struct {
		name string
		date time.Time
		want int
	}{
		{"Monday starts the week", day(2021, time.January, 4), monday},
		{"Sunday ends the week", day(2021, time.January, 10), monday},
		{"next Monday starts the next week", day(2021, time.January, 11), monday + 1},
		{"Thursday before the year boundary", day(2020, time.December, 31), monday - 1},
		{"Sunday before the year boundary", day(2021, time.January, 3), monday - 1},
		{"Monday of the week before", day(2020, time.December, 28), monday - 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := WeekIndex(tt.date); got != tt.want {
				t.Errorf("WeekIndex(%s) = %d; want %d", tt.date.Format("2006-01-02"), got, tt.want)
			}
		})
	}
}

// Bug it catches: a weekly level taken from the first day of the week, or
// from whichever order the points happened to arrive in.
func TestWeeklyLevels_KeepsTheLastObservationOfEachWeek(t *testing.T) {
	t.Parallel()
	points := []Point{
		{day(2021, time.January, 6), 12}, // Wednesday
		{day(2021, time.January, 4), 10}, // Monday
		{day(2021, time.January, 8), 15}, // Friday, the last of that week
		{day(2021, time.January, 12), 20},
	}
	got := WeeklyLevels(points)
	first := WeekIndex(day(2021, time.January, 4))
	if len(got) != 2 || got[first] != 15 || got[first+1] != 20 {
		t.Errorf("WeeklyLevels() = %v; want 15 for the first week and 20 for the second", got)
	}
}

// Bug it catches: a return across a missing week, which is not a weekly return
// and would exaggerate the move.
func TestReturns_SkipsAWeekWhoseNeighbourIsMissing(t *testing.T) {
	t.Parallel()
	// Week 13 follows a gap (week 12 is missing). Week 15 follows a level of
	// zero, so its return is undefined. Week 14 is a real fall to zero.
	levels := map[int]float64{10: 100, 11: 110, 13: 99, 14: 0, 15: 50}
	got := Returns(levels)
	if len(got) != 2 || math.Abs(got[11]-0.10) > 1e-12 || got[14] != -1 {
		t.Errorf("Returns(%v) = %v; want week 11 at +10%% and week 14 at -100%% only", levels, got)
	}
}

func TestChanges_IsTheWeeklyDifference(t *testing.T) {
	t.Parallel()
	got := Changes(map[int]float64{1: 1000, 2: 1100, 3: 1050})
	if len(got) != 2 || got[2] != 100 || got[3] != -50 {
		t.Errorf("Changes() = %v; want +100 and -50", got)
	}
}

// Bug it catches: a row that mixes the values of different weeks, which would
// make every regression meaningless.
func TestAlign_KeepsOnlyTheWeeksPresentInEverySeries(t *testing.T) {
	t.Parallel()
	a := map[int]float64{1: 1, 2: 2, 3: 3, 5: 5}
	b := map[int]float64{2: 20, 3: 30, 4: 40, 5: 50}
	weeks, rows := Align(a, b)
	if !slices.Equal(weeks, []int{2, 3, 5}) {
		t.Fatalf("Align() weeks = %v; want [2 3 5]", weeks)
	}
	want := [][]float64{{2, 20}, {3, 30}, {5, 50}}
	for i := range want {
		if !slices.Equal(rows[i], want[i]) {
			t.Errorf("Align() row %d = %v; want %v", i, rows[i], want[i])
		}
	}
}

// sample builds y = intercept + b1*x1 + b2*x2 + noise from a fixed seed. The
// regressors have different scales (standard deviation 2 and 0.5) so that a
// conversion back to the original units cannot be skipped unnoticed.
func sample(seed uint64, n int, noise float64) (y []float64, x [][]float64) {
	rng := rand.New(rand.NewPCG(seed, 1))
	for i := 0; i < n; i++ {
		x1, x2 := rng.NormFloat64()*2, rng.NormFloat64()*0.5
		x = append(x, []float64{x1, x2})
		y = append(y, 0.5+1.2*x1-0.7*x2+rng.NormFloat64()*noise)
	}
	return y, x
}

// Bug it catches: betas that come back in standardized units, or an intercept
// that does not undo the centering.
func TestRidge_RecoversKnownBetasWithoutPenalty(t *testing.T) {
	t.Parallel()
	y, x := sample(7, 600, 0.05)
	fit, err := Ridge(y, x, 1e-9)
	if err != nil {
		t.Fatalf("Ridge() error = %v; want nil", err)
	}
	if math.Abs(fit.Beta[0]-1.2) > 0.02 || math.Abs(fit.Beta[1]+0.7) > 0.05 || math.Abs(fit.Intercept-0.5) > 0.02 || fit.R2 < 0.99 {
		t.Errorf("Ridge() = %+v; want betas 1.2 and -0.7, intercept 0.5, R2 above 0.99", fit)
	}
}

// Two regressors that move together share the weight, and the total is kept.
// Bug it catches: the very split the penalty exists to produce, QQQ and SPY
// getting similar betas instead of large opposite ones. It also shows what
// ridge does to a portfolio whose truth sits on only one of them.
func TestRidge_SharesTheWeightBetweenCollinearRegressors(t *testing.T) {
	t.Parallel()
	rng := rand.New(rand.NewPCG(11, 1))
	var y []float64
	var x [][]float64
	for i := 0; i < 400; i++ {
		a := rng.NormFloat64()
		b := a + rng.NormFloat64()*0.02 // 0.999 correlated with a
		x = append(x, []float64{a, b})
		y = append(y, 1.0*a+rng.NormFloat64()*0.1) // the truth is all on the first regressor
	}
	fit, err := Ridge(y, x, 0.1)
	if err != nil {
		t.Fatalf("Ridge() error = %v; want nil", err)
	}
	if sum := fit.Beta[0] + fit.Beta[1]; math.Abs(sum-1) > 0.1 {
		t.Errorf("betas %v add up to %v; want about 1", fit.Beta, sum)
	}
	if diff := math.Abs(fit.Beta[0] - fit.Beta[1]); diff > 0.2 {
		t.Errorf("betas %v differ by %v; want the weight shared almost evenly", fit.Beta, diff)
	}
}

// Bug it catches: a result that looks fine in sample and is useless out of
// it, which is the only reason to hold data back.
func TestRSquared_OutOfSample(t *testing.T) {
	t.Parallel()
	y, x := sample(21, 400, 0.2)
	train, test := 280, 280
	fit, err := Ridge(y[:train], x[:train], 1e-6)
	if err != nil {
		t.Fatalf("Ridge() error = %v; want nil", err)
	}
	if r2, err := fit.RSquared(y[test:], x[test:]); err != nil || r2 < 0.95 {
		t.Errorf("RSquared(real relation) = %v, %v; want above 0.95", r2, err)
	}
	// The same fit applied to a y that has nothing to do with x explains nothing.
	rng := rand.New(rand.NewPCG(99, 1))
	noise := make([]float64, len(y)-test)
	for i := range noise {
		noise[i] = rng.NormFloat64()
	}
	if r2, err := fit.RSquared(noise, x[test:]); err != nil || r2 > 0.05 {
		t.Errorf("RSquared(noise) = %v, %v; want about zero or below", r2, err)
	}
}

func TestRidge_RejectsWhatItCannotFit(t *testing.T) {
	t.Parallel()
	y, x := sample(3, 50, 0.1)
	constant := make([][]float64, len(x))
	for i := range constant {
		constant[i] = []float64{1, x[i][1]}
	}
	dependent := make([][]float64, len(x))
	for i := range dependent {
		dependent[i] = []float64{x[i][0], x[i][0] * 2}
	}
	tests := []struct {
		name   string
		y      []float64
		x      [][]float64
		lambda float64
	}{
		{"mismatched lengths", y[:10], x, 0},
		{"no observations", nil, nil, 0},
		{"too few observations", y[:3], x[:3], 0},
		{"negative lambda", y, x, -1},
		{"constant regressor", y, constant, 0},
		{"linearly dependent regressors without a penalty", y, dependent, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if _, err := Ridge(tt.y, tt.x, tt.lambda); err == nil {
				t.Errorf("Ridge(%s) error = nil; want an error", tt.name)
			}
		})
	}
	// The penalty is what makes the dependent case solvable.
	if _, err := Ridge(y, dependent, 0.1); err != nil {
		t.Errorf("Ridge(dependent, lambda 0.1) error = %v; want nil, the penalty makes it solvable", err)
	}
}
