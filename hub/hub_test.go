package hub_test

import (
	"sync"
	"testing"

	"github.com/dmitrymomot/go-router/hub"
)

func drain[T any](ch <-chan T) []T {
	var out []T
	for {
		select {
		case v, ok := <-ch:
			if !ok {
				return out
			}
			out = append(out, v)
		default:
			return out
		}
	}
}

func TestPublishReachesTheTopicOnly(t *testing.T) {
	h := hub.New[string](hub.Config{})
	a1, a2, b := h.Subscribe("a"), h.Subscribe("a"), h.Subscribe("b")
	defer a1.Close()
	defer a2.Close()
	defer b.Close()

	if n := h.Publish("a", "hi"); n != 2 {
		t.Errorf("Publish = %d, want 2", n)
	}
	if got := drain(a1.C); len(got) != 1 || got[0] != "hi" {
		t.Errorf("a1 got %v", got)
	}
	if got := drain(b.C); len(got) != 0 {
		t.Errorf("b got %v, want nothing", got)
	}
	if n := h.Broadcast("all"); n != 3 {
		t.Errorf("Broadcast = %d, want 3", n)
	}
	if h.Subscribers("a") != 2 || h.Topics() != 2 || a1.Topic() != "a" {
		t.Errorf("Subscribers = %d, Topics = %d", h.Subscribers("a"), h.Topics())
	}
	if n := h.Publish("nobody", "x"); n != 0 {
		t.Errorf("Publish to an empty topic = %d", n)
	}
}

func TestCloseForgetsTheSubscriber(t *testing.T) {
	h := hub.New[int](hub.Config{})
	s := h.Subscribe("t")
	s.Close()
	s.Close()
	if _, ok := <-s.C; ok {
		t.Error("C is open after Close")
	}
	if h.Subscribers("t") != 0 || h.Topics() != 0 {
		t.Errorf("the hub still holds the subscriber")
	}
	if n := h.Publish("t", 1); n != 0 {
		t.Errorf("Publish after Close = %d", n)
	}
}

func TestDropNewest(t *testing.T) {
	h := hub.New[int](hub.Config{Buffer: 2})
	s := h.Subscribe("t")
	defer s.Close()
	for i := range 5 {
		h.Publish("t", i)
	}
	if got := drain(s.C); len(got) != 2 || got[0] != 0 || got[1] != 1 {
		t.Errorf("got %v, want the first two", got)
	}
	if s.Dropped() != 3 {
		t.Errorf("Dropped = %d, want 3", s.Dropped())
	}
}

func TestDropOldest(t *testing.T) {
	h := hub.New[int](hub.Config{Buffer: 2, Policy: hub.DropOldest})
	s := h.Subscribe("t")
	defer s.Close()
	for i := range 5 {
		h.Publish("t", i)
	}
	if got := drain(s.C); len(got) != 2 || got[0] != 3 || got[1] != 4 {
		t.Errorf("got %v, want the last two", got)
	}
	if s.Dropped() != 3 {
		t.Errorf("Dropped = %d, want 3", s.Dropped())
	}
}

func TestDisconnect(t *testing.T) {
	h := hub.New[int](hub.Config{Buffer: 1, Policy: hub.Disconnect})
	slow, fast := h.Subscribe("t"), h.Subscribe("t")
	defer fast.Close()
	h.Publish("t", 1)
	<-fast.C
	if n := h.Publish("t", 2); n != 1 {
		t.Errorf("Publish = %d, want 1: the slow one is cut", n)
	}
	if got := drain(slow.C); len(got) != 1 || got[0] != 1 {
		t.Errorf("slow got %v, want 1 and then a close", got)
	}
	if _, ok := <-slow.C; ok {
		t.Error("the slow subscription is still open")
	}
	if h.Subscribers("t") != 1 {
		t.Errorf("Subscribers = %d, want 1", h.Subscribers("t"))
	}
}

func TestHubClose(t *testing.T) {
	h := hub.New[int](hub.Config{})
	s := h.Subscribe("t")
	h.Close()
	if _, ok := <-s.C; ok {
		t.Error("C is open after Hub.Close")
	}
	s.Close()
	late := h.Subscribe("t")
	if _, ok := <-late.C; ok {
		t.Error("a subscription to a closed hub is open")
	}
	late.Close()
}

func TestConcurrentPublishAndClose(t *testing.T) {
	h := hub.New[int](hub.Config{Buffer: 4, Policy: hub.DropOldest})
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			s := h.Subscribe("t")
			for range 50 {
				drain(s.C)
			}
			s.Close()
		})
		wg.Go(func() {
			for i := range 200 {
				h.Publish("t", i)
			}
		})
	}
	wg.Wait()
	h.Close()
}

func TestNewPanics(t *testing.T) {
	for name, cfg := range map[string]hub.Config{"negative buffer": {Buffer: -1}, "unknown policy": {Policy: 9}} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s did not panic", name)
				}
			}()
			hub.New[int](cfg)
		}()
	}
}
