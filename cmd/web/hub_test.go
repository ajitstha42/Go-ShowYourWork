package main

import (
	"testing"
	"time"
)

func receiveHubEvent(t *testing.T, client *hubClient) []byte {
	t.Helper()
	select {
	case payload, ok := <-client.send:
		if !ok {
			t.Fatal("client send channel closed")
		}
		return payload
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for hub event")
		return nil
	}
}

func TestChatHubRoutesByConversation(t *testing.T) {
	hub := newChatHub()
	defer hub.Close()

	first, ok := hub.subscribe(10)
	if !ok {
		t.Fatal("subscribe first client failed")
	}
	second, ok := hub.subscribe(20)
	if !ok {
		t.Fatal("subscribe second client failed")
	}

	hub.publish(10, []byte(`{"type":"messages"}`))
	if got := string(receiveHubEvent(t, first)); got != `{"type":"messages"}` {
		t.Errorf("first client got %q", got)
	}
	select {
	case got := <-second.send:
		t.Errorf("second client received event for another conversation: %q", got)
	default:
	}

	hub.publish(20, []byte("second"))
	if got := string(receiveHubEvent(t, second)); got != "second" {
		t.Errorf("second client got %q", got)
	}
}

func TestChatHubUnsubscribeStopsEvents(t *testing.T) {
	hub := newChatHub()
	defer hub.Close()

	client, ok := hub.subscribe(10)
	if !ok {
		t.Fatal("subscribe failed")
	}
	hub.unsubscribe(client)

	select {
	case _, open := <-client.send:
		if open {
			t.Fatal("unsubscribed client send channel is still open")
		}
	case <-time.After(time.Second):
		t.Fatal("unsubscribed client send channel was not closed")
	}

	hub.publish(10, []byte("ignored"))
	select {
	case _, open := <-client.send:
		if open {
			t.Fatal("unsubscribed client received an event")
		}
	case <-time.After(50 * time.Millisecond):
	}
}

func TestChatHubSlowClientDoesNotBlock(t *testing.T) {
	hub := newChatHub()
	defer hub.Close()

	if _, ok := hub.subscribe(10); !ok {
		t.Fatal("subscribe slow client failed")
	}

	// The broadcast channel holds 64 events. Publishing more than that while a
	// client never reads only completes if the hub drops for the slow client
	// instead of blocking on its full send buffer.
	const events = 100
	published := make(chan struct{})
	go func() {
		for i := 0; i < events; i++ {
			hub.publish(10, []byte("burst"))
		}
		close(published)
	}()

	select {
	case <-published:
	case <-time.After(time.Second):
		t.Fatal("publish blocked on a slow client")
	}
}

func TestChatHubCloseUnblocksClients(t *testing.T) {
	hub := newChatHub()
	client, ok := hub.subscribe(10)
	if !ok {
		t.Fatal("subscribe failed")
	}

	hub.Close()

	select {
	case _, open := <-client.send:
		if open {
			t.Fatal("client send channel is still open after Close")
		}
	case <-time.After(time.Second):
		t.Fatal("client send channel was not closed on Close")
	}

	if _, ok := hub.subscribe(10); ok {
		t.Fatal("subscribe succeeded after Close")
	}
	hub.publish(10, []byte("ignored"))
	hub.Close() // idempotent
}
