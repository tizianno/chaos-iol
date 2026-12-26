package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/tizianno/chaos-iol/internal/domain"
)

// maxPortfolioBytes is the largest portfolio the command reads. It is the same
// cap as the body of an HTTP request to the server.
const maxPortfolioBytes = 1 << 20

// readPortfolio decodes a portfolio written in the flat JSON of the MCP tools
// and of examples/tech-heavy.json: positions, cash_ars, cash_usd and
// fx_rate_ccl. An unknown field, data after the JSON object, or more than
// maxPortfolioBytes is an error. The errors name what is wrong and never repeat
// the content of the portfolio. Validation of the values is left to
// domain.NewPortfolio.
func readPortfolio(r io.Reader) (domain.RawPortfolio, error) {
	data, err := io.ReadAll(io.LimitReader(r, maxPortfolioBytes+1))
	if err != nil {
		return domain.RawPortfolio{}, fmt.Errorf("read portfolio: %w", err)
	}
	if len(data) > maxPortfolioBytes {
		return domain.RawPortfolio{}, fmt.Errorf("the portfolio is larger than %d bytes", maxPortfolioBytes)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var raw domain.RawPortfolio
	if err = dec.Decode(&raw); err != nil {
		return domain.RawPortfolio{}, fmt.Errorf("decode the portfolio: %w", err)
	}
	if err = dec.Decode(new(json.RawMessage)); !errors.Is(err, io.EOF) {
		return domain.RawPortfolio{}, errors.New("decode the portfolio: unexpected data after the JSON object")
	}
	return raw, nil
}

// readPortfolioFile reads a portfolio from the file at path.
func readPortfolioFile(path string) (domain.RawPortfolio, error) {
	f, err := os.Open(path)
	if err != nil {
		return domain.RawPortfolio{}, fmt.Errorf("open the portfolio file: %w", err)
	}
	defer func() { _ = f.Close() }() // read only: a failed close loses nothing
	return readPortfolio(f)
}
