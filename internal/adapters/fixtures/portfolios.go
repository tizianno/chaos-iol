// Package fixtures holds synthetic portfolios for offline runs and tests.
// Nothing here comes from a real account.
package fixtures

import "github.com/tizianno/chaos-iol/internal/domain"

// Names lists the available fixtures in a fixed order.
func Names() []string {
	return nil
}

// Get returns a fixture by name.
func Get(name string) (domain.RawPortfolio, bool) {
	return domain.RawPortfolio{}, false
}
