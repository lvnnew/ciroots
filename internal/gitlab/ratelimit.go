package gitlab

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"
)

// DefaultMaxRateWait is how long we will sleep for a 429 before giving up.
const DefaultMaxRateWait = time.Minute

// RateLimitError means GitLab asked us to wait longer than we will.
type RateLimitError struct {
	RetryAfter time.Duration
	Path       string
}

func (e *RateLimitError) Error() string {
	return fmt.Sprintf("GitLab rate limited (Retry-After %s)", e.RetryAfter.Round(time.Second))
}

func IsRateLimited(err error) bool {
	var re *RateLimitError
	return errors.As(err, &re)
}

// RateLimitRetryAfter extracts the wait from a RateLimitError.
func RateLimitRetryAfter(err error) time.Duration {
	var re *RateLimitError
	if errors.As(err, &re) {
		return re.RetryAfter
	}
	return 0
}

type rateLimitGate struct {
	mu       sync.Mutex
	noticed  bool
	OnNotice func(wait time.Duration)
	MaxWait  time.Duration
}

func (g *rateLimitGate) maxWait() time.Duration {
	if g.MaxWait > 0 {
		return g.MaxWait
	}
	return DefaultMaxRateWait
}

func (g *rateLimitGate) notice(wait time.Duration) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.noticed {
		return
	}
	g.noticed = true
	if g.OnNotice != nil {
		g.OnNotice(wait)
	}
}

func (g *rateLimitGate) handle(ctx context.Context, hdr http.Header, path string) error {
	wait := retryAfter(hdr, 5*time.Second)
	g.notice(wait)

	max := g.maxWait()
	if deadline, ok := ctx.Deadline(); ok {
		rem := time.Until(deadline)
		if rem < 0 {
			rem = 0
		}
		if rem < max {
			max = rem
		}
	}
	if wait > max {
		return &RateLimitError{RetryAfter: wait, Path: path}
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(wait):
		return nil
	}
}
