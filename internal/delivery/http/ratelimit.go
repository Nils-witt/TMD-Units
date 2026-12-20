package http

import (
	"sync"
	"time"
)

// rateLimiter is a token bucket per key, in memory: each key may spend
// burst tokens at once, and earns rate tokens a second back. Buckets that
// have filled up again are forgotten, so the map only holds the keys that
// were busy lately.
type rateLimiter struct {
	rate  float64
	burst float64
	now   func() time.Time

	mu        sync.Mutex
	buckets   map[string]*bucket
	lastSweep time.Time
}

type bucket struct {
	tokens float64
	at     time.Time
}

func newRateLimiter(rate, burst float64) *rateLimiter {
	return &rateLimiter{rate: rate, burst: burst, now: time.Now, buckets: map[string]*bucket{}}
}

// allow spends a token of key's bucket and reports whether there was one.
func (l *rateLimiter) allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()

	b := l.refill(key)
	if b.tokens < 1 {
		return false
	}

	b.tokens--

	return true
}

// exhausted reports whether key's bucket is empty, without spending.
func (l *rateLimiter) exhausted(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()

	return l.refill(key).tokens < 1
}

// refill returns key's bucket with the tokens earned since it was last
// used. l.mu must be held.
func (l *rateLimiter) refill(key string) *bucket {
	now := l.now()
	l.sweep(now)

	b, ok := l.buckets[key]
	if !ok {
		b = &bucket{tokens: l.burst, at: now}
		l.buckets[key] = b

		return b
	}

	b.tokens = min(l.burst, b.tokens+now.Sub(b.at).Seconds()*l.rate)
	b.at = now

	return b
}

// sweep forgets the buckets that are full again, at most once per the time
// an empty bucket takes to fill. l.mu must be held.
func (l *rateLimiter) sweep(now time.Time) {
	fill := time.Duration(l.burst / l.rate * float64(time.Second))
	if now.Sub(l.lastSweep) < fill {
		return
	}

	l.lastSweep = now

	for key, b := range l.buckets {
		if b.tokens+now.Sub(b.at).Seconds()*l.rate >= l.burst {
			delete(l.buckets, key)
		}
	}
}
