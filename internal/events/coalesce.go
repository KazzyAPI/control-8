package events

import (
	"sync"
	"time"
)

// Coalescer limits a busy source to one call per key in each period (EVT-005). A call inside the period schedules one more at its end,
// and the calls until then are dropped, so the function has to read the newest state itself. Tests replace Now and After.
type Coalescer struct {
	Every time.Duration
	Now   func() time.Time
	After func(d time.Duration, f func())

	mu   sync.Mutex
	last map[string]time.Time
	wait map[string]bool
}

// NewCoalescer returns a Coalescer on the real clock.
func NewCoalescer(every time.Duration) *Coalescer {
	return &Coalescer{Every: every, Now: time.Now, After: func(d time.Duration, f func()) { time.AfterFunc(d, f) },
		last: map[string]time.Time{}, wait: map[string]bool{}}
}

// Do calls f now, at the end of the period, or not at all when a call is already waiting.
func (c *Coalescer) Do(key string, f func()) {
	c.mu.Lock()
	if c.wait[key] {
		c.mu.Unlock()
		return
	}
	left := c.Every - c.Now().Sub(c.last[key])
	if left <= 0 {
		c.last[key] = c.Now()
		c.mu.Unlock()
		f()
		return
	}
	c.wait[key] = true
	c.mu.Unlock()
	c.After(left, func() {
		c.mu.Lock()
		delete(c.wait, key)
		c.last[key] = c.Now()
		c.mu.Unlock()
		f()
	})
}
