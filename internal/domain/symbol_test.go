package domain

import (
	"errors"
	"strings"
	"testing"
)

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

// A symbol reaches reports and logs, so markup, spaces, and control characters
// must be stopped at the boundary, in positions and in quotes alike.
func TestCheckSymbol(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		in      string
		wantErr bool
	}{
		{"plain ticker", "NVDA", false},
		{"dollar species", "AL30D", false},
		{"LECAP", "S29E7", false},
		{"class share with a dot", "BRK.B", false},
		{"markup", "<script>alert(1)</script>", true},
		{"space inside", "AL 30", true},
		{"escape sequence", "AL30\x1b[31m", true},
		{"newline", "AL30\nFAKE", true},
		{"accented letter", "ÑANDU", true},
		{"long s that upper-cases to S", "ſPY", true},
		{"too long", "ABCDEFGHIJKLMNOPQRSTU", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := checkSymbol("symbol", tt.in, NormalizeSymbol(tt.in))
			if (err != nil) != tt.wantErr {
				t.Errorf("checkSymbol(%q) error = %v; wantErr %v", tt.in, err, tt.wantErr)
			}
		})
	}
}

// A long symbol with a character that is not allowed should be told about the
// character, which is the real problem, and not about its length.
func TestCheckSymbol_ReportsTheCharacterBeforeTheLength(t *testing.T) {
	t.Parallel()

	in := "ÑÑÑÑÑÑÑÑÑÑÑÑ" // 12 characters, 24 bytes
	err := checkSymbol("symbol", in, NormalizeSymbol(in))
	var fe *FieldError
	if !errors.As(err, &fe) || !strings.Contains(fe.Reason, "may only contain") {
		t.Errorf("checkSymbol(%q) error = %v; want the allowed-characters message", in, err)
	}
}

func TestSymbolIsCheckedInPositionsAndQuotes(t *testing.T) {
	t.Parallel()

	_, err := NewPortfolio(RawPortfolio{Positions: []Position{pos("<b>x</b>", "1", "100", USD)}, FXRateCCL: dec("1762")})
	wantFieldError(t, "position with markup in the symbol", err)
	_, err = NewAntidoteRequest(AntidoteRequest{Mode: ModeCashInjection, Quotes: []Quote{{Symbol: "G L D", Price: dec("10"), Currency: ARS}}})
	wantFieldError(t, "quote with a space in the symbol", err)
}
