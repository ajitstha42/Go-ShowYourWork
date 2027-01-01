package main

import (
	"sync"
	"sync/atomic"
)

const hubClientBuffer = 16

// chatEvent is a notification for one conversation. Clients re-fetch the
// server-rendered messages partial when they receive it.
type chatEvent struct {
	conversationID int64
	payload        []byte
}

// hubClient is one subscribed WebSocket connection. The hub owns send and is
// the only goroutine that sends to or closes it.
type hubClient struct {
	conversationID int64
	send           chan []byte
}

// chatHub fans out conversation events to subscribed clients. All shared state
// is owned by the single run goroutine, so the map needs no mutex.
type chatHub struct {
	register   chan *hubClient
	unregister chan *hubClient
	broadcast  chan chatEvent
	done       chan struct{}
	closed     atomic.Bool
	closeOnce  sync.Once
}

func newChatHub() *chatHub {
	h := &chatHub{
		register:   make(chan *hubClient),
		unregister: make(chan *hubClient),
		broadcast:  make(chan chatEvent, 64),
		done:       make(chan struct{}),
	}
	go h.run()
	return h
}

// subscribe registers a client for one conversation. It returns false when
// the hub has been closed.
func (h *chatHub) subscribe(conversationID int64) (*hubClient, bool) {
	if h.closed.Load() {
		return nil, false
	}
	client := &hubClient{
		conversationID: conversationID,
		send:           make(chan []byte, hubClientBuffer),
	}
	select {
	case h.register <- client:
		if h.closed.Load() {
			return nil, false
		}
		return client, true
	case <-h.done:
		return nil, false
	}
}

// unsubscribe removes a client and closes its send channel.
func (h *chatHub) unsubscribe(client *hubClient) {
	select {
	case h.unregister <- client:
	case <-h.done:
	}
}

// publish notifies every client subscribed to conversationID. Slow clients
// drop duplicate notifications instead of blocking the sender; their pending
// notification will still trigger a refresh of the latest messages.
func (h *chatHub) publish(conversationID int64, payload []byte) {
	select {
	case h.broadcast <- chatEvent{conversationID: conversationID, payload: payload}:
	case <-h.done:
	}
}

// Close stops the hub and closes every client's send channel.
func (h *chatHub) Close() {
	h.closeOnce.Do(func() {
		h.closed.Store(true)
		close(h.done)
	})
}

func (h *chatHub) run() {
	clients := make(map[*hubClient]struct{})
	for {
		select {
		case client := <-h.register:
			clients[client] = struct{}{}
		case client := <-h.unregister:
			if _, ok := clients[client]; !ok {
				continue
			}
			delete(clients, client)
			close(client.send)
		case event := <-h.broadcast:
			for client := range clients {
				if client.conversationID != event.conversationID {
					continue
				}
				select {
				case client.send <- event.payload:
				default:
				}
			}
		case <-h.done:
			for client := range clients {
				delete(clients, client)
				close(client.send)
			}
			return
		}
	}
}
