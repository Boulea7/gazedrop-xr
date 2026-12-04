package handshake

import (
	"sync"
	"time"
)

const (
	// DefaultHandshakeRateLimit caps unauthenticated handshake requests per
	// client key (typically source IP) per DefaultHandshakeRateWindow. Each
	// /handshake/init performs an ephemeral X25519 key generation and ECDH,
	// so an unlimited LAN endpoint would let a peer burn CPU with floods.
	DefaultHandshakeRateLimit  = 60
	DefaultHandshakeRateWindow = time.Minute
)

// RateLimiter is a concurrency-safe fixed-window counter for expensive
// handshake operations. The zero value is not usable; construct with
// NewRateLimiter.
type RateLimiter struct {
	mu      sync.Mutex
	limit   int
	window  time.Duration
	nowFn   func() time.Time
	buckets map[string]*rateWindow
}

type rateWindow struct {
	start time.Time
	count int
}

// NewRateLimiter creates a limiter allowing limit events per key per window.
// Non-positive values fall back to the package defaults.
func NewRateLimiter(limit int, window time.Duration) *RateLimiter {
	if limit <= 0 {
		limit = DefaultHandshakeRateLimit
	}
	if window <= 0 {
		window = DefaultHandshakeRateWindow
	}
	return &RateLimiter{
		limit:   limit,
		window:  window,
		nowFn:   time.Now,
		buckets: make(map[string]*rateWindow),
	}
}

// Allow reports whether the next event for key is within the quota. A rejected
// event is not counted, so a client that backs off is not penalized.
func (l *RateLimiter) Allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.nowFn()
	b, ok := l.buckets[key]
	if !ok || !now.Before(b.start.Add(l.window)) {
		l.buckets[key] = &rateWindow{start: now, count: 1}
		l.pruneLocked(now)
		return true
	}
	if b.count >= l.limit {
		return false
	}
	b.count++
	return true
}

// pruneLocked drops expired windows so the map stays bounded by the number of
// distinct active clients. Caller holds l.mu.
func (l *RateLimiter) pruneLocked(now time.Time) {
	for key, b := range l.buckets {
		if !now.Before(b.start.Add(l.window)) {
			delete(l.buckets, key)
		}
	}
}
