// Package events is the in-process event bus with a replay ring (10-events EVT-001..004, D-55).
package events

import (
	"sync"
	"time"
)

const (
	defaultReplay = 10000
	queueSize     = 256
)

// Event is one message of the stream. Data is the payload of its type (10, catalogue). The fields without a JSON name decide who
// receives it and are never sent.
type Event struct {
	ID        uint64    `json:"-"`
	Type      string    `json:"type"`
	At        time.Time `json:"at"`
	Namespace string    `json:"namespace"`
	Data      any       `json:"data"`

	// Requester is the user a grant, an access request or a membership is about.
	Requester string `json:"-"`
	// Product is a product id: its members receive the event too (PRD-011).
	Product string `json:"-"`
	// Group is the approver group of a grant when the event was published (PRD-024).
	Group string `json:"-"`
}

// Sub is one subscriber. The bus closes C when the subscriber is too slow (EVT-001) or unsubscribes.
type Sub struct{ C chan Event }

// Bus hands every event to every subscriber and keeps the newest ones for clients that reconnect. next is the ID of the next event and
// base that of the oldest one kept; they are equal while the ring is empty.
type Bus struct {
	mu         sync.Mutex
	ring       []Event
	size       int
	next, base uint64
	subs       map[*Sub]struct{}
}

// New returns a bus that keeps replay events. IDs start at the time in milliseconds times 1000, so they never go back after a restart
// (EVT-002).
func New(replay int, now time.Time) *Bus {
	if replay <= 0 {
		replay = defaultReplay
	}
	id := uint64(max(now.UnixMilli(), 0)) * 1000
	return &Bus{size: replay, next: id, base: id, subs: map[*Sub]struct{}{}}
}

// Publish never blocks and never fails its caller (EVT-001, EVT-004).
func (b *Bus) Publish(e Event) {
	b.mu.Lock()
	defer b.mu.Unlock()
	e.ID = b.next
	b.next++
	b.ring = append(b.ring, e)
	if len(b.ring) > b.size {
		b.ring = b.ring[1:]
		b.base++
	}
	for s := range b.subs {
		select {
		case s.C <- e:
		default:
			b.drop(s)
		}
	}
}

// Subscribe registers a subscriber together with the events after last, so none is missed or sent twice. last is the Last-Event-ID, or
// nil. reset means that the events since then are no longer known (EVT-011).
func (b *Bus) Subscribe(last *uint64) (s *Sub, replay []Event, reset bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if last != nil {
		if *last+1 < b.base || *last >= b.next {
			reset = true
		} else {
			replay = append(replay, b.ring[*last+1-b.base:]...)
		}
	}
	s = &Sub{C: make(chan Event, queueSize)}
	b.subs[s] = struct{}{}
	return s, replay, reset
}

// Unsubscribe ends a subscription; ending it twice does no harm.
func (b *Bus) Unsubscribe(s *Sub) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.drop(s)
}

func (b *Bus) drop(s *Sub) {
	if _, ok := b.subs[s]; ok {
		delete(b.subs, s)
		close(s.C)
	}
}
