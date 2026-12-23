// Package background runs work that no request waits for.
package background

import (
	"context"
	"log/slog"
	"runtime/debug"
	"time"
)

// Guard runs fn and logs a panic instead of letting it end the process, the way net/http does for requests: one object that nobody
// expected must not stop every other app from being served.
func Guard(what string, fn func()) {
	defer func() {
		if r := recover(); r != nil {
			slog.Error("panic in background work", "work", what, "panic", r, "stack", string(debug.Stack()))
		}
	}()
	fn()
}

// Clock starts a ticker and returns its channel and its stop function. Tests replace it.
type Clock func(time.Duration) (<-chan time.Time, func())

// Ticker is the real Clock.
func Ticker(d time.Duration) (<-chan time.Time, func()) {
	t := time.NewTicker(d)
	return t.C, t.Stop
}

// Every runs fn now and then on every tick until ctx ends. A panic ends that run only.
func Every(ctx context.Context, d time.Duration, clock Clock, what string, fn func()) {
	tick, stop := clock(d)
	defer stop()
	for {
		Guard(what, fn)
		select {
		case <-ctx.Done():
			return
		case <-tick:
		}
	}
}

// Sleep waits for d and reports false when ctx ends first.
func Sleep(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}
