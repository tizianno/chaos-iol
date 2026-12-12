// Package report renders attack and antidote results as terminal text or a
// self-contained HTML file, and writes that file inside a confined directory.
package report

import (
	"errors"

	"github.com/tizianno/chaos-iol/internal/domain"
)

// RenderTerminal renders the terminal report.
func RenderTerminal(data domain.ReportData, color bool) (string, error) {
	return "", errors.New("not implemented")
}

// RenderHTML renders the HTML report. The output is deterministic.
func RenderHTML(data domain.ReportData) ([]byte, error) {
	return nil, errors.New("not implemented")
}
