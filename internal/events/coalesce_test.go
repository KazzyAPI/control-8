package events

import (
	"testing"
	"time"
)

// EVT-005: at most one call per key per second, trailing flush runs once (fake clock).
// The first event goes out at once and the ones after it become one at the end of the window, which counts as sent. Keys do not affect
// each other.
func TestEVT005_Coalescer(t *testing.T) {
	now := time.Unix(1000, 0)
	var pending []func()
	c := NewCoalescer(time.Second)
	c.Now = func() time.Time { return now }
	c.After = func(_ time.Duration, f func()) { pending = append(pending, f) }
	n := 0
	f := func() { n++ }
	c.Do("d1", f)
	for i := 0; i < 5; i++ {
		now = now.Add(100 * time.Millisecond)
		c.Do("d1", f)
	}
	c.Do("d2", f)
	if n != 2 || len(pending) != 1 {
		t.Fatalf("n=%d pending=%d", n, len(pending))
	}
	now = now.Add(time.Second)
	pending[0]()
	if n != 3 {
		t.Fatalf("trailing flush: n=%d", n)
	}
	c.Do("d1", f)
	if n != 3 || len(pending) != 2 {
		t.Fatalf("n=%d pending=%d", n, len(pending))
	}
}
