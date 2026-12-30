package gitlab

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestRateLimitLongRetryAfterStops(t *testing.T) {
	var hits atomic.Int32
	var notices atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Retry-After", "3600")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"Retry later"}`))
	}))
	defer srv.Close()

	c := New(srv.URL, "")
	c.MaxRateWait = time.Second
	c.MaxRetries = 2
	c.HTTP = srv.Client()
	c.OnRateLimit = func(wait time.Duration) {
		notices.Add(1)
		if wait < time.Hour {
			t.Fatalf("expected ~3600s wait, got %s", wait)
		}
	}

	start := time.Now()
	_, _, err := c.do(context.Background(), http.MethodGet, "/groups/acme/projects", nil)
	elapsed := time.Since(start)
	if !IsRateLimited(err) {
		t.Fatalf("want RateLimitError, got %v", err)
	}
	if notices.Load() != 1 {
		t.Fatalf("notice once, got %d", notices.Load())
	}
	if elapsed > 5*time.Second {
		t.Fatalf("should not sleep an hour, elapsed %s", elapsed)
	}
	if hits.Load() < 1 {
		t.Fatal("expected at least one request")
	}
}

func TestRateLimitShortRetryAfterWaits(t *testing.T) {
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if n.Add(1) == 1 {
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[]`))
	}))
	defer srv.Close()

	c := New(srv.URL, "")
	c.MaxRateWait = 5 * time.Second
	c.HTTP = srv.Client()
	body, _, err := c.do(context.Background(), http.MethodGet, "/groups/acme/projects", nil)
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != "[]" {
		t.Fatalf("%s", body)
	}
}
