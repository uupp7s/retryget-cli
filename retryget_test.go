package main

import (
	"context"
	"errors"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func testPolicy() Policy {
	p := DefaultPolicy()
	p.Base = time.Millisecond
	p.Max = 8 * time.Millisecond
	p.Jitter = 0
	return p
}

func TestBackoffDoublesAndCaps(t *testing.T) {
	p := DefaultPolicy()
	p.Jitter = 0
	rnd := rand.New(rand.NewSource(1))
	if got := p.Backoff(1, rnd); got != p.Base {
		t.Fatalf("attempt 1 = %v, want %v", got, p.Base)
	}
	if got := p.Backoff(2, rnd); got != 2*p.Base {
		t.Fatalf("attempt 2 = %v, want %v", got, 2*p.Base)
	}
	if got := p.Backoff(40, rnd); got != p.Max {
		t.Fatalf("attempt 40 = %v, want cap %v", got, p.Max)
	}
}

func TestValidateRejectsZeroAttempts(t *testing.T) {
	p := DefaultPolicy()
	p.Attempts = 0
	if err := p.Validate(); err == nil {
		t.Fatal("expected validation error")
	}
}

func TestRetryAfterSeconds(t *testing.T) {
	h := http.Header{}
	h.Set("Retry-After", "3")
	d, ok := RetryAfter(h, time.Now())
	if !ok || d != 3*time.Second {
		t.Fatalf("got %v %v", d, ok)
	}
}

func TestRetryAfterDate(t *testing.T) {
	now := time.Date(2024, 3, 1, 12, 0, 0, 0, time.UTC)
	h := http.Header{}
	h.Set("Retry-After", now.Add(90*time.Second).Format(http.TimeFormat))
	d, ok := RetryAfter(h, now)
	if !ok || d != 90*time.Second {
		t.Fatalf("got %v %v", d, ok)
	}
}

func TestRetryAfterMissing(t *testing.T) {
	if _, ok := RetryAfter(http.Header{}, time.Now()); ok {
		t.Fatal("expected no retry-after value")
	}
}

func TestGetRetriesThenSucceeds(t *testing.T) {
	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		if hits < 3 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("ok"))
	}))
	defer srv.Close()
	f := NewFetcher(testPolicy())
	res, err := f.Get(context.Background(), srv.URL)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.Attempts != 3 || string(res.Body) != "ok" {
		t.Fatalf("got attempts=%d body=%q", res.Attempts, res.Body)
	}
}

func TestGetGivesUp(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer srv.Close()
	f := NewFetcher(testPolicy())
	res, err := f.Get(context.Background(), srv.URL)
	if !errors.Is(err, ErrAttemptsExhausted) {
		t.Fatalf("got %v, want exhausted", err)
	}
	if res.Attempts != 4 {
		t.Fatalf("attempts = %d, want 4", res.Attempts)
	}
}
