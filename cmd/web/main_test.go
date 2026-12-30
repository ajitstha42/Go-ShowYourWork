package main

import (
	"net/http"
	"testing"
	"time"
)

func TestNewServerTimeouts(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})

	srv := newServer(":9000", handler)

	if srv.Addr != ":9000" {
		t.Errorf("Addr = %q, want :9000", srv.Addr)
	}
	if srv.Handler == nil {
		t.Fatal("Handler is nil")
	}
	if srv.ReadHeaderTimeout != 5*time.Second {
		t.Errorf("ReadHeaderTimeout = %v, want 5s", srv.ReadHeaderTimeout)
	}
	if srv.ReadTimeout != 2*time.Minute {
		t.Errorf("ReadTimeout = %v, want 2m", srv.ReadTimeout)
	}
	if srv.WriteTimeout != 2*time.Minute {
		t.Errorf("WriteTimeout = %v, want 2m", srv.WriteTimeout)
	}
	if srv.IdleTimeout != 60*time.Second {
		t.Errorf("IdleTimeout = %v, want 60s", srv.IdleTimeout)
	}
}
