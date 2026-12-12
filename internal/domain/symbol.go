package domain

import (
	"fmt"
	"strconv"
	"strings"
)

// MaxSymbolLength is the longest symbol accepted after normalization.
const MaxSymbolLength = 20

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

// checkSymbol validates an external symbol that was already normalized. Only
// letters, digits, '.', '-' and '_' are allowed, so a symbol can never carry
// markup, spaces, or control characters into a report or a log line. The
// original is quoted in the error for the same reason.
func checkSymbol(field, original, normalized string) error {
	quoted := strconv.Quote(original)
	if normalized == "" {
		return &FieldError{Field: field, Value: quoted, Reason: "must not be empty"}
	}
	if len(normalized) > MaxSymbolLength {
		return &FieldError{Field: field, Value: quoted, Reason: fmt.Sprintf("must be at most %d characters", MaxSymbolLength)}
	}
	for _, r := range normalized {
		isLetter := r >= 'A' && r <= 'Z'
		isDigit := r >= '0' && r <= '9'
		if !isLetter && !isDigit && r != '.' && r != '-' && r != '_' {
			return &FieldError{Field: field, Value: quoted, Reason: "may only contain letters, digits, '.', '-' and '_'"}
		}
	}
	return nil
}
