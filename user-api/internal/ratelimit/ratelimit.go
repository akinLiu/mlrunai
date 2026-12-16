// Package ratelimit implements a small in-memory token-bucket rate limiter
// keyed by an arbitrary string (client IP, API key id, ...).
package ratelimit

import (
	"sync"
	"time"
)

type bucket struct {
	tokens   float64
	lastSeen time.Time
}

// Limiter is a concurrency-safe token-bucket limiter. Each key has a bucket
// with capacity equal to the per-minute allowance and refills continuously at
// perMinute/60 tokens per second.
type Limiter struct {
	mu      sync.Mutex
	buckets map[string]*bucket
	rate    float64 // tokens per second
	burst   float64 // bucket capacity
	now     func() time.Time
}

// New creates a limiter allowing perMinute requests per key (with burst equal
// to the per-minute allowance). A value <= 0 disables limiting.
func New(perMinute int) *Limiter {
	l := &Limiter{
		buckets: make(map[string]*bucket),
		now:     time.Now,
	}
	if perMinute > 0 {
		l.rate = float64(perMinute) / 60.0
		l.burst = float64(perMinute)
	}
	return l
}

// SetClock overrides the time source (used in tests).
func (l *Limiter) SetClock(fn func() time.Time) { l.now = fn }

// Allow reports whether an event for key is allowed right now, consuming one
// token when it is.
func (l *Limiter) Allow(key string) bool {
	if l.burst <= 0 {
		return true // limiter disabled
	}
	now := l.now()
	l.mu.Lock()
	defer l.mu.Unlock()

	// Opportunistically prune stale buckets to keep memory bounded.
	if len(l.buckets) > 10000 {
		for k, b := range l.buckets {
			if now.Sub(b.lastSeen) > 10*time.Minute {
				delete(l.buckets, k)
			}
		}
	}

	b, ok := l.buckets[key]
	if !ok {
		b = &bucket{tokens: l.burst, lastSeen: now}
		l.buckets[key] = b
	}
	elapsed := now.Sub(b.lastSeen).Seconds()
	if elapsed > 0 {
		b.tokens += elapsed * l.rate
		if b.tokens > l.burst {
			b.tokens = l.burst
		}
		b.lastSeen = now
	}
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}
