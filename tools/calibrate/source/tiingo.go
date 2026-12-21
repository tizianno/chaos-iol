package source

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"time"

	"github.com/tizianno/chaos-iol/tools/calibrate/estimate"
)

// TiingoBaseURL is the address of Tiingo's API.
const TiingoBaseURL = "https://api.tiingo.com"

// tickerPattern is what a Tiingo ticker may look like. Checking it keeps a
// value from the configuration out of the URL and the cache path.
var tickerPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.\-]{0,9}$`)

// Tiingo downloads end-of-day prices. The token goes in a header, never in the
// URL, so it cannot end up in a cache key or an error.
type Tiingo struct {
	fetcher *fetcher
	baseURL string
	token   string
}

// NewTiingo returns a client for the API at baseURL. An empty token is an
// error, so a missing TIINGO_API_KEY stops the run before any request.
func NewTiingo(baseURL, token string, o Options) (*Tiingo, error) {
	if token == "" {
		return nil, errors.New("the Tiingo API key is empty; set TIINGO_API_KEY")
	}
	f, err := newFetcher(o)
	if err != nil {
		return nil, err
	}
	return &Tiingo{fetcher: f, baseURL: baseURL, token: token}, nil
}

// DailyPrices returns the adjusted closing price of ticker for each trading day
// from start to end. The adjusted price includes splits and dividends, so the
// returns computed from it are total returns. Days without a positive price
// are left out.
func (t *Tiingo) DailyPrices(ctx context.Context, ticker string, start, end time.Time) ([]estimate.Point, error) {
	if !tickerPattern.MatchString(ticker) {
		return nil, fmt.Errorf("ticker %q is not valid", ticker)
	}
	query := url.Values{
		"startDate": {start.Format(time.DateOnly)},
		"endDate":   {end.Format(time.DateOnly)},
	}
	endpoint := fmt.Sprintf("%s/tiingo/daily/%s/prices?%s", t.baseURL, url.PathEscape(ticker), query.Encode())
	header := http.Header{
		"Authorization": {"Token " + t.token},
		"Content-Type":  {"application/json"},
	}
	body, err := t.fetcher.get(ctx, endpoint, header, t.token)
	if err != nil {
		return nil, fmt.Errorf("tiingo %s: %w", ticker, err)
	}
	var rows []struct {
		Date     string   `json:"date"`
		AdjClose *float64 `json:"adjClose"`
	}
	if err := json.Unmarshal(body, &rows); err != nil {
		return nil, fmt.Errorf("tiingo %s: decode: %w", ticker, err)
	}
	points := make([]estimate.Point, 0, len(rows))
	for _, r := range rows {
		if r.AdjClose == nil || *r.AdjClose <= 0 {
			continue
		}
		date, err := time.Parse(time.RFC3339, r.Date)
		if err != nil {
			return nil, fmt.Errorf("tiingo %s: date %q: %w", ticker, r.Date, err)
		}
		points = append(points, estimate.Point{Date: date, Value: *r.AdjClose})
	}
	return points, nil
}
