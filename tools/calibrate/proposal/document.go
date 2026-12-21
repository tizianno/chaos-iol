package proposal

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/tizianno/chaos-iol/internal/domain"
)

// SchemaVersion is the version of the JSON document.
const SchemaVersion = "1"

// Document is the JSON proposal. It is for a person to review: nothing reads it
// back into the catalog.
type Document struct {
	SchemaVersion string `json:"schema_version"`
	// AsOf is the end date of the data, as YYYY-MM-DD.
	AsOf        string     `json:"as_of"`
	Assumptions []string   `json:"assumptions"`
	Assets      []AssetDoc `json:"assets"`
	// Impact is the stress test of the sample portfolios under both sets of betas.
	Impact []FixtureImpact `json:"impact"`
}

// AssetDoc is one asset of the document.
type AssetDoc struct {
	Symbol string `json:"symbol"`
	// Method says where the betas come from: regression, identity, definition,
	// analytical, alias or keep.
	Method string `json:"method"`
	Ticker string `json:"ticker,omitempty"`
	Note   string `json:"note"`
	// Kept is true when the catalog betas stay.
	Kept     bool                          `json:"kept"`
	Current  map[domain.RiskFactor]float64 `json:"current"`
	Proposed map[domain.RiskFactor]float64 `json:"proposed"`
	Changes  []Change                      `json:"changes"`
	Clamped  []domain.RiskFactor           `json:"clamped"`
	Windows  []Window                      `json:"windows"`
	Warnings []string                      `json:"warnings"`
}

// NewDocument builds the document, with the assets sorted by symbol. The date
// comes from the caller, so the result does not depend on the clock.
func NewDocument(asOf time.Time, assumptions []string, entries []Entry, impact []FixtureImpact) Document {
	assets := make([]AssetDoc, 0, len(entries))
	for _, e := range entries {
		assets = append(assets, AssetDoc{
			Symbol:   e.Symbol,
			Method:   string(e.Method),
			Ticker:   e.Ticker,
			Note:     e.Note,
			Kept:     e.Kept,
			Current:  e.Current,
			Proposed: e.Proposed,
			Changes:  e.Changes(),
			Clamped:  e.Clamped,
			Windows:  e.Windows,
			Warnings: e.Warnings,
		})
	}
	slices.SortFunc(assets, func(a, b AssetDoc) int { return strings.Compare(a.Symbol, b.Symbol) })
	return Document{
		SchemaVersion: SchemaVersion,
		AsOf:          asOf.UTC().Format(time.DateOnly),
		Assumptions:   append([]string{}, assumptions...),
		Assets:        assets,
		Impact:        append([]FixtureImpact{}, impact...),
	}
}

// Marshal returns the document as indented JSON with a final newline. Map keys
// are sorted by the encoder, so the bytes are the same on every run.
func (d Document) Marshal() ([]byte, error) {
	b, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("encode proposal: %w", err)
	}
	return append(b, '\n'), nil
}
