// Package proposal holds what the calibration proposes for each asset: the new
// betas next to the catalog ones, how each was obtained, and the evidence. It
// builds the JSON document and a resolver that applies the proposal in memory.
// It never writes the catalog.
package proposal

import (
	"fmt"
	"maps"
	"math"

	"github.com/tizianno/chaos-iol/internal/domain"
	"github.com/tizianno/chaos-iol/tools/calibrate/fit"
	"github.com/tizianno/chaos-iol/tools/calibrate/plan"
)

const (
	// DiffThreshold is the change in a beta, in absolute value, that the report
	// flags for a closer look. A change of exactly this size is not flagged.
	DiffThreshold = 0.3
	// betaDecimals is the precision of the catalog betas.
	betaDecimals = 2
	// statDecimals is the precision shown for R2.
	statDecimals = 4
)

// Window is the calibration of one asset over one window length.
type Window struct {
	Years int `json:"years"`
	// Weeks is the number of weekly returns used.
	Weeks int `json:"weeks"`
	// Lambda is the ridge penalty chosen for this window.
	Lambda        float64 `json:"lambda"`
	R2InSample    float64 `json:"r2_in_sample"`
	R2OutOfSample float64 `json:"r2_out_of_sample"`
	// Betas are the catalog betas this window would give.
	Betas map[domain.RiskFactor]float64 `json:"betas"`
	// Error says why the window could not be calibrated.
	Error string `json:"error,omitempty"`
}

// Entry is the proposal for one asset.
type Entry struct {
	Symbol string
	Method plan.Method
	// Ticker is the series regressed, for a regression.
	Ticker string
	Note   string
	// Current are the catalog betas.
	Current map[domain.RiskFactor]float64
	// Proposed are the full betas of the asset if the proposal is adopted. It is
	// empty when Kept is true.
	Proposed map[domain.RiskFactor]float64
	// Kept is true when the catalog betas stay, because there is no data or the
	// calibration failed. Warnings say why.
	Kept bool
	// Clamped lists the factors whose beta was cut to the catalog limit.
	Clamped  []domain.RiskFactor
	Windows  []Window
	Warnings []string
}

// Change is one beta that differs between the catalog and the proposal.
type Change struct {
	Factor   domain.RiskFactor `json:"factor"`
	Current  float64           `json:"current"`
	Proposed float64           `json:"proposed"`
	Delta    float64           `json:"delta"`
	// Flagged is true when the change is larger than DiffThreshold.
	Flagged bool `json:"flagged"`
}

// Regression builds the entry of an asset whose betas come from a regression.
// windows[0] is the base window, and the others are the sensitivity runs. If the
// base window failed, the catalog betas stay and the reason is a warning.
func Regression(t plan.Target, current map[domain.RiskFactor]float64, windows []fit.WindowResult) Entry {
	e := newEntry(t, current)
	e.Windows = make([]Window, 0, len(windows))
	for _, w := range windows {
		e.Windows = append(e.Windows, windowOf(t, w)) // a failed window keeps its error
	}
	if len(windows) == 0 {
		return keep(e, "no window was calibrated")
	}
	if windows[0].Err != nil {
		return keep(e, fmt.Sprintf("the base window failed: %v", windows[0].Err))
	}
	coef, err := fit.Coefficients(t.Regressors, windows[0].Result.Final.Beta)
	if err != nil {
		return keep(e, fmt.Sprintf("the base window is inconsistent with the plan: %v", err))
	}
	betas, clamped := t.Betas(coef)
	e.Proposed = roundBetas(betas)
	e.Clamped = append([]domain.RiskFactor{}, clamped...) // non-nil, so JSON has [] and not null
	return e
}

// windowOf turns a fit result into a Window with the catalog betas it implies.
func windowOf(t plan.Target, w fit.WindowResult) Window {
	out := Window{Years: w.Years, Betas: map[domain.RiskFactor]float64{}}
	if w.Err != nil {
		out.Error = w.Err.Error()
		return out
	}
	coef, err := fit.Coefficients(t.Regressors, w.Result.Final.Beta)
	if err != nil {
		out.Error = err.Error()
		return out
	}
	betas, _ := t.Betas(coef) // the clamp is reported for the base window only
	out.Weeks = w.Result.NTrain + w.Result.NTest
	out.Lambda = w.Result.Lambda
	out.R2InSample = round(w.Result.Final.R2, statDecimals)
	out.R2OutOfSample = round(w.Result.OutOfSampleR2, statDecimals)
	out.Betas = roundBetas(betas)
	return out
}

// Fixed builds the entry of an asset whose betas are true by definition.
func Fixed(t plan.Target, current map[domain.RiskFactor]float64) Entry {
	e := newEntry(t, current)
	e.Proposed = maps.Clone(t.Fixed)
	if e.Proposed == nil {
		e.Proposed = map[domain.RiskFactor]float64{}
	}
	if t.Native == domain.USD {
		e.Proposed[domain.FactorFXCCL] = 0 // the catalog requires it for a dollar asset
	}
	e.Proposed = roundBetas(e.Proposed)
	return e
}

// Analytical builds the entry of a peso fixed-income asset: only ARS_RATES
// changes, and the other catalog betas stay. detail says how the value came out.
func Analytical(t plan.Target, current map[domain.RiskFactor]float64, ratesBeta float64, detail string) Entry {
	e := newEntry(t, current)
	e.Proposed = maps.Clone(current)
	if e.Proposed == nil {
		e.Proposed = map[domain.RiskFactor]float64{}
	}
	e.Proposed[domain.FactorARSRates] = ratesBeta
	e.Proposed = roundBetas(e.Proposed)
	if detail != "" {
		e.Note += ": " + detail
	}
	return e
}

// Alias builds the entry of an asset that copies another one. If the source is
// kept, the alias is kept too.
func Alias(t plan.Target, current map[domain.RiskFactor]float64, source Entry) Entry {
	e := newEntry(t, current)
	if source.Kept {
		return keep(e, fmt.Sprintf("the source %s is kept", t.AliasOf))
	}
	e.Proposed = maps.Clone(source.Proposed)
	return e
}

// Kept builds the entry of an asset whose catalog betas stay, with the reason.
func Kept(t plan.Target, current map[domain.RiskFactor]float64, reason string) Entry {
	return keep(newEntry(t, current), reason)
}

func newEntry(t plan.Target, current map[domain.RiskFactor]float64) Entry {
	e := Entry{
		Symbol:   t.Symbol,
		Method:   t.Method,
		Ticker:   t.Ticker,
		Note:     t.Note,
		Current:  maps.Clone(current),
		Proposed: map[domain.RiskFactor]float64{},
		Clamped:  []domain.RiskFactor{},
		Windows:  []Window{},
		Warnings: []string{},
	}
	if e.Current == nil {
		e.Current = map[domain.RiskFactor]float64{}
	}
	return e
}

func keep(e Entry, reason string) Entry {
	e.Kept = true
	e.Proposed = map[domain.RiskFactor]float64{}
	e.Clamped = []domain.RiskFactor{}
	e.Warnings = append(e.Warnings, reason)
	return e
}

// Changes lists the betas that differ, in the fixed factor order. A kept entry
// has none.
func (e Entry) Changes() []Change {
	out := []Change{}
	if e.Kept {
		return out
	}
	for _, f := range domain.AllFactors {
		cur, prop := e.Current[f], e.Proposed[f]
		if cur == 0 && prop == 0 {
			continue
		}
		// delta is rounded, so a change from 0.85 to 0.55 is exactly the threshold
		// delta is rounded, so a change from 0.85 to 0.55 is exactly the threshold
		delta := round(prop-cur, betaDecimals)
		out = append(out, Change{
			Factor:   f,
			Current:  cur,
			Proposed: prop,
			Delta:    delta,
			Flagged:  math.Abs(delta) > DiffThreshold,
		})
	}
	return out
}

func roundBetas(in map[domain.RiskFactor]float64) map[domain.RiskFactor]float64 {
	out := make(map[domain.RiskFactor]float64, len(in))
	for f, v := range in {
		out[f] = round(v, betaDecimals)
	}
	return out
}

// round rounds to the given decimals, half away from zero. Adding zero turns
// a negative zero into a plain zero, which JSON would otherwise print as -0.
func round(v float64, decimals int) float64 {
	scale := math.Pow(10, float64(decimals))
	return math.Round(v*scale)/scale + 0
}
