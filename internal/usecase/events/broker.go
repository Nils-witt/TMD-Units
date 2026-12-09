// Package events fans the unit events out to the streams that subscribed:
// the in-process hub behind /api/units/events.
package events

import (
	"sync"

	"nilswitt.dev/tmd-units/internal/domain"
)

// subscriberBuffer is how many events a subscriber may fall behind before it
// is dropped.
const subscriberBuffer = 64

// Broker fans unit events out to subscribers.
type Broker struct {
	mu   sync.Mutex
	subs map[chan domain.Event]struct{}
}

// NewBroker returns a Broker without subscribers.
func NewBroker() *Broker {
	return &Broker{subs: make(map[chan domain.Event]struct{})}
}

// Subscribe returns a channel of events and a function that ends the
// subscription. The channel is closed when the subscription ends, either by
// calling cancel or because the subscriber fell too far behind; a subscriber
// whose channel closes on its own has missed events and should resync.
func (b *Broker) Subscribe() (<-chan domain.Event, func()) {
	ch := make(chan domain.Event, subscriberBuffer)

	b.mu.Lock()
	b.subs[ch] = struct{}{}
	b.mu.Unlock()

	return ch, func() {
		b.mu.Lock()
		defer b.mu.Unlock()

		b.remove(ch)
	}
}

// Publish sends ev to every subscriber without blocking.
func (b *Broker) Publish(ev domain.Event) {
	b.mu.Lock()
	defer b.mu.Unlock()

	for ch := range b.subs {
		select {
		case ch <- ev:
		default:
			b.remove(ch)
		}
	}
}

// remove must be called with mu held.
func (b *Broker) remove(ch chan domain.Event) {
	if _, ok := b.subs[ch]; ok {
		delete(b.subs, ch)
		close(ch)
	}
}
