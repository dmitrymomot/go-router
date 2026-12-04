// Package hub fans messages out to the subscribers of a topic, in this
// process: the room of a chat, the live view of one document, the
// notifications of one user. It is what a server-sent event stream or a
// WebSocket reads from, so neither has to hand-roll a room.
//
//	rooms := hub.New[Message](hub.Config{})
//
//	// a server-sent event stream
//	func events(c *Context) error {
//		sub := rooms.Subscribe(c.Param("room"))
//		defer sub.Close()
//		return sse.Serve(c, sub.C, sse.JSON[Message]("message"))
//	}
//
//	// a post
//	rooms.Publish(c.Param("room"), msg)
//
// Every subscriber has a buffer, and Publish never waits: what happens to a
// subscriber whose buffer is full is the [Policy] of the hub. The default,
// [DropNewest], skips the message for that subscriber alone, so a slow reader
// misses messages rather than holding up the room.
//
// The hub lives in one process. With several instances, put a broker such as
// Redis or Postgres LISTEN/NOTIFY in front: each instance subscribes to it
// and publishes what it receives to its own hub.
package hub

import (
	"sync"
	"sync/atomic"
)

// DefaultBuffer is the buffer of a subscriber when Config.Buffer is zero.
const DefaultBuffer = 32

// Policy says what Publish does for a subscriber whose buffer is full.
type Policy uint8

const (
	// DropNewest skips the new message for that subscriber.
	DropNewest Policy = iota
	// DropOldest drops the oldest message in the buffer to make room, so the
	// subscriber always has the latest, as a live view of a value wants.
	DropOldest
	// Disconnect ends the subscription: its channel closes, and the reader
	// reconnects and catches up, as a client that must not miss a message
	// wants.
	Disconnect
)

// Config configures [New]. Buffer is the buffer of each subscriber, and
// [DefaultBuffer] when zero. Policy is what happens when it is full.
type Config struct {
	Buffer int
	Policy Policy
}

// Hub fans messages of type T out to the subscribers of each topic. Build one
// with [New]; the zero Hub is invalid. A Hub is safe for concurrent use.
type Hub[T any] struct {
	topics map[string]map[*Subscription[T]]struct{}
	cfg    Config
	mu     sync.RWMutex
	closed bool
}

// New builds a [Hub].
//
// New panics on a negative Buffer and on an unknown Policy.
func New[T any](cfg Config) *Hub[T] {
	if cfg.Buffer < 0 {
		panic("hub: New needs a Buffer of zero or more")
	}
	if cfg.Policy > Disconnect {
		panic("hub: New got an unknown Policy")
	}
	if cfg.Buffer == 0 {
		cfg.Buffer = DefaultBuffer
	}
	return &Hub[T]{topics: make(map[string]map[*Subscription[T]]struct{}), cfg: cfg}
}

// Subscription is one reader of a topic. Read the messages from C, which
// closes when the subscription ends: on Close, on [Hub.Close], and under
// [Disconnect] when the reader fell behind. Always call Close, typically
// deferred, so the hub forgets the reader.
type Subscription[T any] struct {
	// C carries the messages of the topic.
	C <-chan T

	ch      chan T
	hub     *Hub[T]
	topic   string
	dropped atomic.Uint64
	mu      sync.Mutex // serializes the sends to ch with its close
	ended   bool
}

// Topic reports the topic of the subscription.
func (s *Subscription[T]) Topic() string { return s.topic }

// Dropped reports how many messages this subscriber missed because its buffer
// was full.
func (s *Subscription[T]) Dropped() uint64 { return s.dropped.Load() }

// Close ends the subscription and closes C. A second call does nothing.
func (s *Subscription[T]) Close() {
	s.hub.mu.Lock()
	if subs := s.hub.topics[s.topic]; subs != nil {
		delete(subs, s)
		if len(subs) == 0 {
			delete(s.hub.topics, s.topic)
		}
	}
	s.hub.mu.Unlock()
	s.end()
}

func (s *Subscription[T]) end() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.ended {
		s.ended = true
		close(s.ch)
	}
}

// Subscribe adds a reader to topic. On a closed hub, the subscription comes
// back already ended, with C closed.
func (h *Hub[T]) Subscribe(topic string) *Subscription[T] {
	ch := make(chan T, h.cfg.Buffer)
	s := &Subscription[T]{C: ch, ch: ch, hub: h, topic: topic}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		s.ended = true
		close(ch)
		return s
	}
	subs := h.topics[topic]
	if subs == nil {
		subs = make(map[*Subscription[T]]struct{})
		h.topics[topic] = subs
	}
	subs[s] = struct{}{}
	return s
}

// Publish sends msg to every subscriber of topic, without waiting for any,
// and reports how many took it. A subscriber whose buffer is full is handled
// by the Policy of the hub.
func (h *Hub[T]) Publish(topic string, msg T) int {
	h.mu.RLock()
	subs := make([]*Subscription[T], 0, len(h.topics[topic]))
	for s := range h.topics[topic] {
		subs = append(subs, s)
	}
	h.mu.RUnlock()

	delivered := 0
	var slow []*Subscription[T]
	for _, s := range subs {
		switch h.deliver(s, msg) {
		case sent:
			delivered++
		case tooSlow:
			slow = append(slow, s)
		}
	}
	for _, s := range slow {
		s.Close()
	}
	return delivered
}

// Broadcast publishes msg to every topic, and reports how many subscribers
// took it.
func (h *Hub[T]) Broadcast(msg T) int {
	h.mu.RLock()
	topics := make([]string, 0, len(h.topics))
	for t := range h.topics {
		topics = append(topics, t)
	}
	h.mu.RUnlock()
	n := 0
	for _, t := range topics {
		n += h.Publish(t, msg)
	}
	return n
}

type outcome uint8

const (
	sent outcome = iota
	skipped
	tooSlow
)

func (h *Hub[T]) deliver(s *Subscription[T], msg T) outcome {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ended {
		return skipped
	}
	select {
	case s.ch <- msg:
		return sent
	default:
	}
	switch h.cfg.Policy {
	case DropOldest:
		select {
		case <-s.ch:
			s.dropped.Add(1)
		default:
		}
		select {
		case s.ch <- msg:
			return sent
		default:
		}
		s.dropped.Add(1)
		return skipped
	case Disconnect:
		s.dropped.Add(1)
		return tooSlow
	default:
		s.dropped.Add(1)
		return skipped
	}
}

// Subscribers reports how many readers topic has.
func (h *Hub[T]) Subscribers(topic string) int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.topics[topic])
}

// Topics reports how many topics have at least one reader.
func (h *Hub[T]) Topics() int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.topics)
}

// Close ends every subscription, so every reader sees its channel close, and
// makes later subscriptions end at once. Call it when the server stops, after
// the drain, or let serve.Draining end the streams first.
func (h *Hub[T]) Close() {
	h.mu.Lock()
	h.closed = true
	topics := h.topics
	h.topics = make(map[string]map[*Subscription[T]]struct{})
	h.mu.Unlock()
	for _, subs := range topics {
		for s := range subs {
			s.end()
		}
	}
}
