package antidote

import (
	"slices"
	"testing"
)

// Scenarios A (the worst), B, and C, with tau = -0.08. B is unaffected today,
// so its floor is min(-0.08, 0) - 0.005 = -0.085. C loses 10%, so its floor is
// min(-0.08, -0.10) - 0.005 = -0.105.
func TestGuard(t *testing.T) {
	t.Parallel()

	ids := []string{"A", "B", "C"}
	before := []float64{-0.20, 0.0, -0.10}
	tests := []struct {
		name  string
		after []float64
		want  rejection
	}{
		{"fixes A, hurts B a little", []float64{-0.12, -0.003, -0.10}, accepted},
		{"fixes A, leaves the others as they were", []float64{-0.12, 0.0, -0.10}, accepted},
		{"hurts B below its floor", []float64{-0.12, -0.09, -0.10}, rejectedFloor},
		{"hurts C below its floor", []float64{-0.12, 0.0, -0.11}, rejectedFloor},
		{"does not improve A", []float64{-0.20, 0.0, -0.10}, rejectedNoImprovement},
		{"makes A worse", []float64{-0.25, 0.0, -0.10}, rejectedNoImprovement},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := guard(ids, before, tt.after, 0, -0.08); got.rejection != tt.want {
				t.Errorf("guard(%s) = %v; want %v", tt.name, got.rejection, tt.want)
			}
		})
	}
}

// B was already as bad as A. Its floor allows -0.205, but the hedge must not
// leave the portfolio with a worst scenario below the old one (-0.20).
func TestGuard_NewWorstScenarioIsRejected(t *testing.T) {
	t.Parallel()

	got := guard([]string{"A", "B"}, []float64{-0.20, -0.20}, []float64{-0.15, -0.203}, 0, -0.08)
	if got.rejection != rejectedNewWorst {
		t.Errorf("guard() = %v; want rejectedNewWorst", got.rejection)
	}
}

// A scenario that gets worse and stays above its floor is allowed, and the
// reader is told about it. Noise is not a side effect.
func TestGuard_ListsSideEffects(t *testing.T) {
	t.Parallel()

	got := guard([]string{"A", "B", "C"}, []float64{-0.20, 0.0, -0.10}, []float64{-0.12, -0.003, -0.10 - 1e-12}, 0, -0.08)
	want := []string{"B: the change in your portfolio goes from +0.00% to -0.30%"}
	if got.rejection != accepted || !slices.Equal(got.sideEffects, want) {
		t.Errorf("guard() = %v, %v; want accepted with %v", got.rejection, got.sideEffects, want)
	}
}

// The side effects come out in a fixed order, whatever the order of the input.
func TestGuard_SideEffectsAreSorted(t *testing.T) {
	t.Parallel()

	got := guard([]string{"A", "Z", "M"}, []float64{-0.20, 0.0, 0.0}, []float64{-0.12, -0.002, -0.001}, 0, -0.08)
	if len(got.sideEffects) != 2 || got.sideEffects[0][0] != 'M' || got.sideEffects[1][0] != 'Z' {
		t.Errorf("guard() side effects = %v; want M before Z", got.sideEffects)
	}
}
