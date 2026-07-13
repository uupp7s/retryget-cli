package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// DefaultUserAgent identifies this client on every outgoing request.
const DefaultUserAgent = "retryget/1.0"

// ErrAttemptsExhausted is returned when every attempt was retried out.
var ErrAttemptsExhausted = errors.New("retryget: attempts exhausted")

// Policy controls how many times a URL is requested and how long to wait.
type Policy struct {
	Attempts int
	Base     time.Duration
	Max      time.Duration
	Jitter   float64
	RetryOn  map[int]bool
}

// DefaultPolicy returns a policy suitable for small status endpoints.
func DefaultPolicy() Policy {
	return Policy{
		Attempts: 4,
		Base:     200 * time.Millisecond,
		Max:      5 * time.Second,
		Jitter:   0.25,
		RetryOn:  map[int]bool{429: true, 500: true, 502: true, 503: true, 504: true},
	}
}

// Validate rejects policies that cannot make progress.
func (p Policy) Validate() error {
	if p.Attempts < 1 {
		return fmt.Errorf("attempts must be at least 1, got %d", p.Attempts)
	}
	if p.Attempts > 10 {
		return fmt.Errorf("attempts must be at most 10, got %d", p.Attempts)
	}
	if p.Base <= 0 {
		return errors.New("base delay must be positive")
	}
	if p.Max < p.Base {
		return errors.New("max delay must be at least the base delay")
	}
	if p.Jitter < 0 || p.Jitter > 1 {
		return errors.New("jitter must be between 0 and 1")
	}
	return nil
}

// Backoff returns the capped exponential delay before the given attempt.
func (p Policy) Backoff(attempt int, rnd *rand.Rand) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	delay := p.Base
	for i := 1; i < attempt; i++ {
		delay *= 2
		if delay >= p.Max {
			delay = p.Max
			break
		}
	}
	if delay > p.Max {
		delay = p.Max
	}
	if p.Jitter > 0 {
		spread := float64(delay) * p.Jitter
		offset := (rnd.Float64()*2 - 1) * spread
		delay = time.Duration(float64(delay) + offset)
		if delay < 0 {
			delay = 0
		}
	}
	return delay
}

// RetryAfter reads the Retry-After header, accepting seconds or an HTTP date.
func RetryAfter(h http.Header, now time.Time) (time.Duration, bool) {
	raw := strings.TrimSpace(h.Get("Retry-After"))
	if raw == "" {
		return 0, false
	}
	if secs, err := strconv.Atoi(raw); err == nil {
		if secs < 0 {
			return 0, false
		}
		return time.Duration(secs) * time.Second, true
	}
	if when, err := http.ParseTime(raw); err == nil {
		d := when.Sub(now)
		if d < 0 {
			d = 0
		}
		return d, true
	}
	return 0, false
}

// Result captures the outcome of fetching a single URL.
type Result struct {
	URL      string
	Status   int
	Attempts int
	Body     []byte
}

// Fetcher performs GET requests under a retry policy.
type Fetcher struct {
	Client *http.Client
	Policy Policy
	Rand   *rand.Rand
}

// NewFetcher builds a fetcher with a 10s per-request timeout.
func NewFetcher(p Policy) *Fetcher {
	return &Fetcher{
		Client: &http.Client{Timeout: 10 * time.Second},
		Policy: p,
		Rand:   rand.New(rand.NewSource(time.Now().UnixNano())),
	}
}

// Get requests url until it succeeds, the policy gives up, or ctx is done.
func (f *Fetcher) Get(ctx context.Context, url string) (Result, error) {
	res := Result{URL: url}
	var lastErr error
	for attempt := 1; attempt <= f.Policy.Attempts; attempt++ {
		res.Attempts = attempt
		body, status, retryAfter, err := f.once(ctx, url)
		if err != nil {
			lastErr = err
		} else {
			res.Status = status
			res.Body = body
			if !f.Policy.RetryOn[status] {
				return res, nil
			}
			lastErr = fmt.Errorf("retryget: %s returned status %d", url, status)
		}
		if attempt == f.Policy.Attempts {
			break
		}
		delay := f.Policy.Backoff(attempt, f.Rand)
		if retryAfter > delay {
			delay = retryAfter
		}
		if delay > f.Policy.Max {
			delay = f.Policy.Max
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return res, ctx.Err()
		case <-timer.C:
		}
	}
	if lastErr == nil {
		lastErr = ErrAttemptsExhausted
	}
	return res, fmt.Errorf("%w: %v", ErrAttemptsExhausted, lastErr)
}

func (f *Fetcher) once(ctx context.Context, url string) ([]byte, int, time.Duration, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, 0, 0, err
	}
	req.Header.Set("User-Agent", DefaultUserAgent)
	resp, err := f.Client.Do(req)
	if err != nil {
		return nil, 0, 0, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, resp.StatusCode, 0, err
	}
	wait, _ := RetryAfter(resp.Header, time.Now())
	return body, resp.StatusCode, wait, nil
}
