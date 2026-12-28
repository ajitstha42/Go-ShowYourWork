package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

type fakePinger struct {
	err error
}

func (f fakePinger) Ping(context.Context) (int32, error) {
	return 1, f.err
}

func testRouter(p pinger) *gin.Engine {
	gin.SetMode(gin.TestMode)
	return (&application{queries: p}).routes()
}

func decodeStatus(t *testing.T, body []byte) string {
	t.Helper()
	var payload struct {
		Status string `json:"status"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	return payload.Status
}

func TestHealthz(t *testing.T) {
	router := testRouter(fakePinger{})

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if got := decodeStatus(t, rec.Body.Bytes()); got != "ok" {
		t.Errorf("body status = %q, want %q", got, "ok")
	}
}

func TestReadyzOK(t *testing.T) {
	router := testRouter(fakePinger{})

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if got := decodeStatus(t, rec.Body.Bytes()); got != "ok" {
		t.Errorf("body status = %q, want %q", got, "ok")
	}
}

func TestReadyzUnavailable(t *testing.T) {
	router := testRouter(fakePinger{err: errors.New("db down")})

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusServiceUnavailable)
	}
	if got := decodeStatus(t, rec.Body.Bytes()); got != "unavailable" {
		t.Errorf("body status = %q, want %q", got, "unavailable")
	}
}

func TestUnknownRouteNotFound(t *testing.T) {
	router := testRouter(fakePinger{})

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/unknown", nil))

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusNotFound)
	}
}
