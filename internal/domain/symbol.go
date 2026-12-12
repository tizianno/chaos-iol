package domain

import "strings"

// NormalizeSymbol trims, uppercases, and strips at most one trailing
// settlement suffix (-CI, -24H, -48H, .BA). The D and C suffixes stay: they
// name the currency species (AL30D, AL30C), not the settlement term.
func NormalizeSymbol(symbol string) string {
	s := strings.ToUpper(strings.TrimSpace(symbol))
	for _, suffix := range []string{"-CI", "-24H", "-48H", ".BA"} {
		if strings.HasSuffix(s, suffix) {
			return strings.TrimSpace(strings.TrimSuffix(s, suffix))
		}
	}
	return s
}
