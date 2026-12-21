// Package source downloads the historical series the calibration tool needs.
// It is a development tool and is not part of the chaos-iol binary: it is the
// only code in the repository that talks to the network, and only when a person
// runs the calibration. Nothing here is imported by the server.
package source

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Options configure how a source reaches the network. The zero value works:
// no cache, no pause between requests, and a 30 second timeout.
type Options struct {
	// HTTPClient is used for every request. Nil means a client with a 30 second
	// timeout. A redirect to another host is always refused.
	HTTPClient *http.Client
	// CacheDir keeps each response on disk, so a second run asks for nothing.
	// Empty disables the cache.
	CacheDir string
	// MinInterval is the shortest time between two requests to the network.
	// Cached responses do not count.
	MinInterval time.Duration
	// MaxRetries is how many times a request is repeated after a 429.
	MaxRetries int
	// MaxBytes limits the size of one response. Zero means 32 MiB.
	MaxBytes int64
	// Now and Sleep are replaced in tests. Nil means the real clock.
	Now   func() time.Time
	Sleep func(ctx context.Context, d time.Duration) error
}

// fetcher is the shared part of the sources: cache, pacing, and retries. It is
// not safe for concurrent use, because the calibration asks for one series at a
// time to respect the free plans.
type fetcher struct {
	client      *http.Client
	cacheDir    string
	minInterval time.Duration
	retries     int
	maxBytes    int64
	now         func() time.Time
	sleep       func(ctx context.Context, d time.Duration) error
	lastRequest time.Time
}

const (
	defaultTimeout   = 30 * time.Second
	defaultMaxBytes  = 32 << 20
	maxRetryAfter    = 5 * time.Minute
	unknownRetryWait = 30 * time.Second
)

func newFetcher(o Options) (*fetcher, error) {
	f := &fetcher{
		client:      o.HTTPClient,
		cacheDir:    o.CacheDir,
		minInterval: o.MinInterval,
		retries:     o.MaxRetries,
		maxBytes:    o.MaxBytes,
		now:         o.Now,
		sleep:       o.Sleep,
	}
	if f.client == nil {
		f.client = &http.Client{Timeout: defaultTimeout}
	}
	// Copy the client so that the redirect rule does not change the caller's.
	copied := *f.client
	copied.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if req.URL.Host != via[0].URL.Host {
			return errors.New("redirect to another host refused")
		}
		return nil
	}
	f.client = &copied
	if f.maxBytes <= 0 {
		f.maxBytes = defaultMaxBytes
	}
	if f.now == nil {
		f.now = time.Now
	}
	if f.sleep == nil {
		f.sleep = sleepContext
	}
	if f.cacheDir != "" {
		if err := os.MkdirAll(f.cacheDir, 0o700); err != nil {
			return nil, fmt.Errorf("create cache directory: %w", err)
		}
	}
	return f, nil
}

func sleepContext(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// get returns the body of url, from the cache when it is there. secret is
// removed from any error text, so a token cannot reach a log or a report.
func (f *fetcher) get(ctx context.Context, url string, header http.Header, secret string) ([]byte, error) {
	if body, ok := f.cached(url); ok {
		return body, nil
	}
	body, err := f.fetch(ctx, url, header, secret)
	if err != nil {
		return nil, err
	}
	if err := f.store(url, body); err != nil {
		return nil, err
	}
	return body, nil
}

func (f *fetcher) fetch(ctx context.Context, url string, header http.Header, secret string) ([]byte, error) {
	for attempt := 0; ; attempt++ {
		if err := f.pace(ctx); err != nil {
			return nil, err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return nil, fmt.Errorf("build request: %w", redact(err, secret))
		}
		req.Header = header.Clone()
		resp, err := f.client.Do(req)
		if err != nil {
			return nil, fmt.Errorf("request: %w", redact(err, secret))
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, f.maxBytes+1))
		closeErr := resp.Body.Close()
		switch {
		case readErr != nil:
			return nil, fmt.Errorf("read response: %w", redact(readErr, secret))
		case closeErr != nil:
			return nil, fmt.Errorf("close response: %w", redact(closeErr, secret))
		case int64(len(body)) > f.maxBytes:
			return nil, fmt.Errorf("response is larger than %d bytes", f.maxBytes)
		case resp.StatusCode == http.StatusTooManyRequests && attempt < f.retries:
			if err := f.sleep(ctx, retryAfter(resp.Header)); err != nil {
				return nil, err
			}
			continue
		case resp.StatusCode < 200 || resp.StatusCode > 299:
			return nil, fmt.Errorf("unexpected status %d: %s", resp.StatusCode, snippet(body, secret))
		}
		return body, nil
	}
}

// pace waits so that two requests are at least MinInterval apart.
func (f *fetcher) pace(ctx context.Context) error {
	if f.minInterval > 0 && !f.lastRequest.IsZero() {
		if wait := f.minInterval - f.now().Sub(f.lastRequest); wait > 0 {
			if err := f.sleep(ctx, wait); err != nil {
				return err
			}
		}
	}
	f.lastRequest = f.now()
	return nil
}

// retryAfter reads the Retry-After header in seconds. A missing or odd value
// gets a fixed wait, and a very long one is capped.
func retryAfter(h http.Header) time.Duration {
	seconds, err := strconv.Atoi(strings.TrimSpace(h.Get("Retry-After")))
	if err != nil || seconds < 0 {
		return unknownRetryWait
	}
	return min(time.Duration(seconds)*time.Second, maxRetryAfter)
}

// redact removes the secret from an error, keeping the rest of its text.
func redact(err error, secret string) error {
	if secret == "" || !strings.Contains(err.Error(), secret) {
		return err
	}
	return errors.New(strings.ReplaceAll(err.Error(), secret, "[redacted]"))
}

// snippet returns the start of a response body for an error message, without
// the secret.
func snippet(body []byte, secret string) string {
	const limit = 200
	text := strings.TrimSpace(string(body))
	if secret != "" {
		text = strings.ReplaceAll(text, secret, "[redacted]")
	}
	if len(text) > limit {
		text = text[:limit] + "..."
	}
	return text
}

func (f *fetcher) cachePath(url string) string {
	sum := sha256.Sum256([]byte(url))
	return filepath.Join(f.cacheDir, hex.EncodeToString(sum[:12])+".json")
}

func (f *fetcher) cached(url string) ([]byte, bool) {
	if f.cacheDir == "" {
		return nil, false
	}
	body, err := os.ReadFile(f.cachePath(url))
	if err != nil {
		return nil, false // a missing or unreadable entry is just a miss
	}
	return body, true
}

// store writes the response through a temporary file, so an interrupted run
// never leaves half a response that later runs would trust.
func (f *fetcher) store(url string, body []byte) error {
	if f.cacheDir == "" {
		return nil
	}
	tmp, err := os.CreateTemp(f.cacheDir, "tmp-*")
	if err != nil {
		return fmt.Errorf("cache: %w", err)
	}
	_, writeErr := tmp.Write(body)
	closeErr := tmp.Close()
	if err := errors.Join(writeErr, closeErr); err != nil {
		return errors.Join(fmt.Errorf("cache: %w", err), os.Remove(tmp.Name()))
	}
	if err := os.Rename(tmp.Name(), f.cachePath(url)); err != nil {
		return errors.Join(fmt.Errorf("cache: %w", err), os.Remove(tmp.Name()))
	}
	return nil
}
