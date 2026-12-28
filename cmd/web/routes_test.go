package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/ajitstha42/go-showyourwork/internal/database"
)

type fakeStore struct {
	pingErr   error
	createErr error
	created   []database.CreateUserParams
}

func (f *fakeStore) Ping(context.Context) (int32, error) {
	return 1, f.pingErr
}

func (f *fakeStore) CreateUser(_ context.Context, arg database.CreateUserParams) (database.CreateUserRow, error) {
	if f.createErr != nil {
		return database.CreateUserRow{}, f.createErr
	}
	f.created = append(f.created, arg)
	return database.CreateUserRow{
		ID:    int64(len(f.created)),
		Email: arg.Email,
		Name:  arg.Name,
		Role:  arg.Role,
	}, nil
}

func testApplication(t *testing.T, store dataStore) *application {
	t.Helper()
	templates, err := newTemplateCache()
	if err != nil {
		t.Fatalf("newTemplateCache: %v", err)
	}
	return &application{queries: store, templates: templates}
}

func testRouter(t *testing.T, store dataStore) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	return testApplication(t, store).routes()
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
	router := testRouter(t, &fakeStore{})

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
	router := testRouter(t, &fakeStore{})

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
	router := testRouter(t, &fakeStore{pingErr: errors.New("db down")})

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusServiceUnavailable)
	}
	if got := decodeStatus(t, rec.Body.Bytes()); got != "unavailable" {
		t.Errorf("body status = %q, want %q", got, "unavailable")
	}
}

func TestHome(t *testing.T) {
	router := testRouter(t, &fakeStore{})

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if !strings.Contains(rec.Body.String(), "ShowYourWork") {
		t.Errorf("home body missing site name")
	}
}

func TestStaticCSS(t *testing.T) {
	router := testRouter(t, &fakeStore{})

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/static/css/main.css", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if !strings.Contains(rec.Body.String(), ":root") {
		t.Errorf("static CSS body unexpected: %q", rec.Body.String())
	}
}

func TestUnknownRouteNotFound(t *testing.T) {
	router := testRouter(t, &fakeStore{})

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/unknown", nil))

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusNotFound)
	}
}
