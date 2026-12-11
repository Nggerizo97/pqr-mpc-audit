package auth

import (
	"sync"
	"time"
)

// Limiter throttles repeated failures per key (e.g. ip|emailIndex) to slow
// down credential stuffing. State is per process (per Lambda instance in AWS,
// where Cognito's own throttling also applies).
type Limiter struct {
	Max    int
	Window time.Duration
	mu     sync.Mutex
	fails  map[string][]time.Time
}

// NewLimiter allows max failures per window.
func NewLimiter(max int, window time.Duration) *Limiter {
	return &Limiter{Max: max, Window: window, fails: map[string][]time.Time{}}
}

const maxTrackedLimiterKeys = 10000

func (l *Limiter) prune(key string, now time.Time) []time.Time {
	src := l.fails[key]
	if len(src) == 0 {
		delete(l.fails, key)
		return nil
	}
	kept := src[:0]
	for _, t := range src {
		if now.Sub(t) < l.Window {
			kept = append(kept, t)
		}
	}
	if len(kept) == 0 {
		delete(l.fails, key)
		return nil
	}
	l.fails[key] = kept
	return kept
}

func (l *Limiter) sweep(now time.Time) {
	if len(l.fails) < maxTrackedLimiterKeys {
		return
	}
	for k := range l.fails {
		l.prune(k, now)
	}
}

// Blocked reports whether key exceeded the failure budget.
func (l *Limiter) Blocked(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.prune(key, time.Now())) >= l.Max
}

// Fail records a failure.
func (l *Limiter) Fail(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	l.sweep(now)
	l.fails[key] = append(l.prune(key, now), now)
}

// Reset clears failures after a success.
func (l *Limiter) Reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.fails, key)
}
