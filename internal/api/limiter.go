package api

import (
	"slices"
	"sync"
	"time"
)

// limiter allows a number of events per key within a sliding window. It is in memory only, so a restart clears it.
type limiter struct {
	window time.Duration

	mu   sync.Mutex
	seen map[string][]time.Time
}

func newLimiter(window time.Duration) *limiter {
	return &limiter{window: window, seen: map[string][]time.Time{}}
}

// take counts one more event for key and reports whether it was within max. Keys whose events have all left the window are forgotten.
func (l *limiter) take(key string, max int, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	for k, at := range l.seen {
		at = slices.DeleteFunc(at, func(t time.Time) bool { return now.Sub(t) >= l.window })
		if len(at) == 0 {
			delete(l.seen, k)
		} else {
			l.seen[k] = at
		}
	}
	if len(l.seen[key]) >= max {
		return false
	}
	l.seen[key] = append(l.seen[key], now)
	return true
}

func (l *limiter) forget(keys ...string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, k := range keys {
		delete(l.seen, k)
	}
}
