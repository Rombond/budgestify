package auth

import (
	"sync"
	"time"
)

// limiter counts login attempts per key (client IP, hashed login) in a sliding window. An attempt is reserved
// before the password is checked, under the same lock as the check, so parallel requests cannot all slip
// through; a successful login releases its reservation.
//
// Memory is bounded: expired entries are swept at most once per sweepEvery, and when maxKeys keys are tracked
// new keys are refused (rate limited) until a sweep frees room. In memory: a restart forgets everything,
// acceptable for a single-instance self-hosted server.
type limiter struct {
	mu        sync.Mutex
	window    time.Duration
	maxKeys   int
	lastSweep time.Time
	tries     map[string][]time.Time
}

const (
	sweepEvery     = time.Minute
	limiterMaxKeys = 100_000
)

// limitedKey is a key and how many attempts it may have in the window.
type limitedKey struct {
	key string
	max int
}

func newLimiter(window time.Duration, maxKeys int) *limiter {
	return &limiter{window: window, maxKeys: maxKeys, tries: map[string][]time.Time{}}
}

// reserve records an attempt for every key, unless one of them is at its limit: then it records nothing and
// returns how long to wait. The returned release undoes the reservation (call it on success).
func (l *limiter) reserve(now time.Time, keys ...limitedKey) (wait time.Duration, release func()) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if now.Sub(l.lastSweep) >= sweepEvery {
		l.sweep(now)
	}
	fresh := 0
	for _, k := range keys {
		t := l.prune(k.key, now)
		if t == nil {
			fresh++
		}
		if len(t) >= k.max {
			wait = max(wait, t[len(t)-k.max].Add(l.window).Sub(now))
		}
	}
	if wait == 0 && len(l.tries)+fresh > l.maxKeys {
		l.sweep(now)
		if len(l.tries)+fresh > l.maxKeys {
			wait = l.window
		}
	}
	if wait > 0 {
		return wait, func() {}
	}
	for _, k := range keys {
		l.tries[k.key] = append(l.tries[k.key], now)
	}
	return 0, func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		for _, k := range keys {
			t := l.tries[k.key]
			for i := len(t) - 1; i >= 0; i-- {
				if t[i].Equal(now) {
					t = append(t[:i], t[i+1:]...)
					break
				}
			}
			if len(t) == 0 {
				delete(l.tries, k.key)
			} else {
				l.tries[k.key] = t
			}
		}
	}
}

// prune drops attempts older than the window and returns what is left (nil when none).
func (l *limiter) prune(key string, now time.Time) []time.Time {
	t := l.tries[key]
	i := 0
	for i < len(t) && !t[i].Add(l.window).After(now) {
		i++
	}
	if i == len(t) {
		delete(l.tries, key)
		return nil
	}
	t = t[i:]
	l.tries[key] = t
	return t
}

func (l *limiter) sweep(now time.Time) {
	l.lastSweep = now
	for k := range l.tries {
		l.prune(k, now)
	}
}
