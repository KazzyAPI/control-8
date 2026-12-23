package background

import (
	"context"
	"testing"
	"time"
)

// TestEvery: a run that panics does not stop the next one, and the loop ends with its context.
func TestEvery(t *testing.T) {
	ticks := make(chan time.Time, 2)
	ticks <- time.Time{}
	ctx, cancel := context.WithCancel(context.Background())
	runs, stopped := 0, false
	Every(ctx, time.Hour, func(time.Duration) (<-chan time.Time, func()) { return ticks, func() { stopped = true } }, "test", func() {
		runs++
		if runs == 2 {
			cancel()
		}
		panic("boom")
	})
	if runs != 2 || !stopped {
		t.Fatalf("runs=%d stopped=%t", runs, stopped)
	}
}
