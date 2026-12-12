package antidote

import (
	"fmt"
	"slices"
)

// sideEffectEpsilon is how much a drawdown has to move to count as a change.
// Below it a difference is float noise, such as 0 against -2e-18.
const sideEffectEpsilon = 1e-9

// rejection says why the guard turned a hedge down.
type rejection int

const (
	accepted rejection = iota
	rejectedNoImprovement
	rejectedFloor
	rejectedNewWorst
)

// verdict is the answer of the Side-Effect Guard for one simulated hedge.
type verdict struct {
	rejection   rejection
	sideEffects []string // scenarios that got worse but stayed above their floor
}

// guard checks a hedge by comparing the drawdown of every scenario before and
// after it, both in the base currency. It never looks at the unrounded size:
// after is the drawdown of the portfolio with the executed trade applied.
//
//	for every scenario s other than the worst one:
//	    floor_s = min(tau, DD_before(s)) - GuardTolerance
//	    reject if DD_after(s) < floor_s
//	for the worst scenario s*:
//	    reject unless DD_after(s*) > DD_before(s*)
//	for all scenarios:
//	    reject if the lowest DD_after is below DD_before(s*)
//
// The last rule stops a hedge from creating a new worst scenario that is worse
// than the one it fixed. A scenario that gets worse and stays above its floor
// is allowed, and is listed in sideEffects, by scenario name so a reader with
// no finance background can follow it. names, before, and after have the same
// order, and worst is the index of s*.
func guard(names []string, before, after []float64, worst int, tau float64) verdict {
	if !(after[worst] > before[worst]) {
		return verdict{rejection: rejectedNoImprovement}
	}
	lowest := after[0]
	for _, dd := range after {
		lowest = min(lowest, dd)
	}
	if lowest < before[worst] {
		// A floor can still let one scenario fall a little below the old worst,
		// so check the floors first to report the more specific reason.
		for i := range names {
			if i != worst && after[i] < min(tau, before[i])-GuardTolerance {
				return verdict{rejection: rejectedFloor}
			}
		}
		return verdict{rejection: rejectedNewWorst}
	}

	var effects []string
	for i, name := range names {
		if i == worst {
			continue
		}
		if after[i] < min(tau, before[i])-GuardTolerance {
			return verdict{rejection: rejectedFloor}
		}
		if after[i] < before[i]-sideEffectEpsilon {
			effects = append(effects, fmt.Sprintf("%s: the change in your portfolio goes from %+.2f%% to %+.2f%%", name, before[i]*100, after[i]*100))
		}
	}
	slices.Sort(effects) // each line starts with the scenario name
	return verdict{rejection: accepted, sideEffects: effects}
}
