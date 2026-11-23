package events

import (
	"sync"
	"time"

	"anqiong/internal/model"
)

type Hub struct {
	mu     sync.RWMutex
	next   int64
	subs   map[int64]chan model.Event
	closed bool
}

func NewHub() *Hub {
	return &Hub{subs: map[int64]chan model.Event{}}
}

func (h *Hub) Subscribe() (int64, chan model.Event) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.next++
	ch := make(chan model.Event, 64)
	h.subs[h.next] = ch
	return h.next, ch
}

func (h *Hub) Unsubscribe(id int64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if ch, ok := h.subs[id]; ok {
		delete(h.subs, id)
		close(ch)
	}
}

func (h *Hub) Publish(evt model.Event) {
	if evt.TS.IsZero() {
		evt.TS = time.Now().UTC()
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	for _, ch := range h.subs {
		select {
		case ch <- evt:
		default:
		}
	}
}
