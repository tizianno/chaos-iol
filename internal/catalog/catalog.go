// Package catalog loads the embedded data files and resolves symbols to asset
// profiles. It performs no I/O beyond reading its embedded files.
package catalog

import (
	"embed"
	"errors"

	"github.com/tizianno/chaos-iol/internal/domain"
)

//go:embed data/*.json
var dataFS embed.FS

// Catalog is the read-only, validated embedded data.
type Catalog struct{}

// Load decodes and validates the embedded data files once, at startup.
func Load() (*Catalog, error) {
	_ = dataFS
	return nil, errors.New("not implemented")
}

// Resolve classifies a normalized symbol. It never fails: unknown symbols
// resolve to an UNKNOWN profile with Resolution "fallback".
func (c *Catalog) Resolve(symbol string) domain.AssetProfile {
	return domain.AssetProfile{}
}

// Scenarios returns the scenarios in file order.
func (c *Catalog) Scenarios() []domain.Scenario {
	return nil
}

// Antidotes returns the curated hedge universe in file order.
func (c *Catalog) Antidotes() []domain.AntidoteDef {
	return nil
}
