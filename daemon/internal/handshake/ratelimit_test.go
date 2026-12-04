package handshake

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type fakeClock struct{ now time.Time }

func (c *fakeClock) get() time.Time { return c.now }

func TestRateLimiterBurstAndWindowReset(t *testing.T) {
	clock := &fakeClock{now: time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)}
	l := NewRateLimiter(3, time.Minute)
	l.nowFn = clock.get

	for i := 0; i < 3; i++ {
		if !l.Allow("192.0.2.10") {
			t.Fatalf("event %d within quota must be allowed", i+1)
		}
	}
	if l.Allow("192.0.2.10") {
		t.Fatal("4th event in the same window must be rejected")
	}
	if l.Allow("192.0.2.10") {
		t.Fatal("5th event must still be rejected")
	}

	// Other client keys have independent buckets.
	if !l.Allow("192.0.2.11") {
		t.Fatal("a different client IP must have its own quota")
	}

	// Advancing past the fixed window resets the quota.
	clock.now = clock.now.Add(time.Minute + time.Second)
	if !l.Allow("192.0.2.10") {
		t.Fatal("events after the window must be allowed again")
	}
}

func TestRateLimiterDefaultsAndZeroValues(t *testing.T) {
	l := NewRateLimiter(0, 0)
	if l.limit != DefaultHandshakeRateLimit || l.window != DefaultHandshakeRateWindow {
		t.Fatalf("defaults not applied: limit=%d window=%s", l.limit, l.window)
	}
	if !l.Allow("k") {
		t.Fatal("default limiter must allow the first event")
	}
}

func TestRateLimiterConcurrentQuota(t *testing.T) {
	l := NewRateLimiter(50, time.Hour)
	var allowed atomic.Int64
	var wg sync.WaitGroup
	for g := 0; g < 16; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 100; i++ {
				if l.Allow("same-key") {
					allowed.Add(1)
				}
			}
		}()
	}
	wg.Wait()
	if got := allowed.Load(); got != 50 {
		t.Fatalf("concurrent allowed events = %d, want exactly the quota 50", got)
	}
}
