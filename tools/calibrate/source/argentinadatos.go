package source

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/tizianno/chaos-iol/tools/calibrate/estimate"
)

// ArgentinaDatosBaseURL is the address of the ArgentinaDatos API, a community
// service with no key. Its numbers are not official, so a result that matters
// should be checked against a second source.
const ArgentinaDatosBaseURL = "https://api.argentinadatos.com"

// ArgentinaDatos downloads the Argentine macro series.
type ArgentinaDatos struct {
	fetcher *fetcher
	baseURL string
}

// NewArgentinaDatos returns a client for the API at baseURL.
func NewArgentinaDatos(baseURL string, o Options) (*ArgentinaDatos, error) {
	f, err := newFetcher(o)
	if err != nil {
		return nil, err
	}
	return &ArgentinaDatos{fetcher: f, baseURL: baseURL}, nil
}

// CCL returns the daily price of the contado con liquidación dollar, in pesos
// per dollar. It is the average of the buy and sell prices when both exist, and
// the one that exists otherwise. Days with neither are left out.
func (a *ArgentinaDatos) CCL(ctx context.Context) ([]estimate.Point, error) {
	var rows []struct {
		Date string   `json:"fecha"`
		Buy  *float64 `json:"compra"`
		Sell *float64 `json:"venta"`
	}
	if err := a.getJSON(ctx, "/v1/cotizaciones/dolares/contadoconliqui", &rows); err != nil {
		return nil, fmt.Errorf("ccl: %w", err)
	}
	points := make([]estimate.Point, 0, len(rows))
	for _, r := range rows {
		var price float64
		switch {
		case r.Buy != nil && r.Sell != nil && *r.Buy > 0 && *r.Sell > 0:
			price = (*r.Buy + *r.Sell) / 2
		case r.Sell != nil && *r.Sell > 0:
			price = *r.Sell
		case r.Buy != nil && *r.Buy > 0:
			price = *r.Buy
		default:
			continue
		}
		date, err := time.Parse(time.DateOnly, r.Date)
		if err != nil {
			return nil, fmt.Errorf("ccl: date %q: %w", r.Date, err)
		}
		points = append(points, estimate.Point{Date: date, Value: price})
	}
	return points, nil
}

// CountryRisk returns the daily country risk (the EMBI spread), in basis points.
func (a *ArgentinaDatos) CountryRisk(ctx context.Context) ([]estimate.Point, error) {
	var rows []struct {
		Date  string   `json:"fecha"`
		Value *float64 `json:"valor"`
	}
	if err := a.getJSON(ctx, "/v1/finanzas/indices/riesgo-pais", &rows); err != nil {
		return nil, fmt.Errorf("country risk: %w", err)
	}
	points := make([]estimate.Point, 0, len(rows))
	for _, r := range rows {
		if r.Value == nil || *r.Value <= 0 {
			continue
		}
		date, err := time.Parse(time.DateOnly, r.Date)
		if err != nil {
			return nil, fmt.Errorf("country risk: date %q: %w", r.Date, err)
		}
		points = append(points, estimate.Point{Date: date, Value: *r.Value})
	}
	return points, nil
}

func (a *ArgentinaDatos) getJSON(ctx context.Context, path string, dst any) error {
	body, err := a.fetcher.get(ctx, a.baseURL+path, http.Header{"Accept": {"application/json"}}, "")
	if err != nil {
		return err
	}
	if err := json.Unmarshal(body, dst); err != nil {
		return fmt.Errorf("decode: %w", err)
	}
	return nil
}
