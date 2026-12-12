package domain

import "testing"

// Duplicate detection and catalog lookup both depend on this one function,
// so a wrong strip would merge or split real positions.
func TestNormalizeSymbol(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		in   string
		want string
	}{
		{"lowercase and spaces", "  al30 ", "AL30"},
		{"settlement suffix CI", "AL30-CI", "AL30"},
		{"settlement suffix 24H", "gd30-24h", "GD30"},
		{"settlement suffix 48H", "AAPL-48H", "AAPL"},
		{"BYMA dot suffix", "ggal.ba", "GGAL"},
		{"dollar species D is kept", "AL30D", "AL30D"},
		{"cable species C is kept", "al30c-24H", "AL30C"},
		{"LECAP ticker is kept", "S29E7", "S29E7"},
		{"only one suffix is stripped", "AL30-CI-24H", "AL30-CI"},
		{"suffix only leaves empty", "-CI", ""},
		{"blank stays empty", "   ", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := NormalizeSymbol(tt.in); got != tt.want {
				t.Errorf("NormalizeSymbol(%q) = %q; want %q", tt.in, got, tt.want)
			}
		})
	}
}
