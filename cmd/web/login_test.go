package main

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgtype"
	"golang.org/x/crypto/bcrypt"

	"github.com/ajitstha42/go-showyourwork/internal/auth"
	"github.com/ajitstha42/go-showyourwork/internal/database"
)

const testPassword = "correct horse battery"

func testUser(t *testing.T, id int64, email, name, role, password string) database.GetUserByEmailRow {
	t.Helper()
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.MinCost)
	if err != nil {
		t.Fatalf("GenerateFromPassword: %v", err)
	}
	return database.GetUserByEmailRow{
		ID:           id,
		Email:        email,
		PasswordHash: string(hash),
		Name:         name,
		Role:         role,
	}
}

func findCookie(rec *httptest.ResponseRecorder, name string) *http.Cookie {
	for _, cookie := range rec.Result().Cookies() {
		if cookie.Name == name {
			return cookie
		}
	}
	return nil
}

func seedSession(t *testing.T, store *fakeStore, user database.GetUserByEmailRow, expires time.Time) string {
	t.Helper()
	store.seedUser(user)

	token, hash, err := auth.NewSessionToken()
	if err != nil {
		t.Fatalf("NewSessionToken: %v", err)
	}
	err = store.CreateSession(context.Background(), database.CreateSessionParams{
		TokenHash: hash,
		UserID:    user.ID,
		ExpiresAt: pgtype.Timestamptz{Time: expires, Valid: true},
	})
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	return token
}

func validLoginValues() url.Values {
	return url.Values{
		"email":    {"ada@example.com"},
		"password": {testPassword},
	}
}

func postFormWithCookie(router http.Handler, path string, form url.Values, cookie *http.Cookie) *httptest.ResponseRecorder {
	values := url.Values{}
	for k, v := range form {
		values[k] = append([]string(nil), v...)
	}
	if values.Get(csrfFieldName) == "" {
		values.Set(csrfFieldName, testCSRFToken)
	}

	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(values.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if cookie != nil {
		req.AddCookie(cookie)
	}
	req.AddCookie(csrfCookie())
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func getWithCookie(router http.Handler, path string, cookie *http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func TestLoginFormGET(t *testing.T) {
	router := testRouter(t, &fakeStore{})

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/login", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	body := rec.Body.String()
	for _, want := range []string{`action="/login"`, `name="email"`, `name="password"`, `autocomplete="current-password"`} {
		if !strings.Contains(body, want) {
			t.Errorf("login form missing %q", want)
		}
	}
}

func TestLoginPostValid(t *testing.T) {
	store := &fakeStore{}
	user := testUser(t, 7, "ada@example.com", "Ada Lovelace", roleRecruitee, testPassword)
	store.seedUser(user)
	router := testRouter(t, store)

	rec := postForm(router, "/login", validLoginValues())

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusSeeOther)
	}
	if loc := rec.Header().Get("Location"); loc != "/" {
		t.Errorf("Location = %q, want /", loc)
	}

	cookie := findCookie(rec, sessionCookieName)
	if cookie == nil {
		t.Fatal("login response missing session cookie")
	}
	if len(cookie.Value) != 43 {
		t.Errorf("cookie token length = %d, want 43", len(cookie.Value))
	}
	if !cookie.HttpOnly {
		t.Error("session cookie is not HttpOnly")
	}
	if cookie.Secure {
		t.Error("session cookie is Secure in development")
	}
	if cookie.SameSite != http.SameSiteLaxMode {
		t.Errorf("SameSite = %v, want Lax", cookie.SameSite)
	}
	if cookie.Path != "/" {
		t.Errorf("Path = %q, want /", cookie.Path)
	}
	if cookie.MaxAge != int(auth.SessionTTL/time.Second) {
		t.Errorf("MaxAge = %d, want %d", cookie.MaxAge, int(auth.SessionTTL/time.Second))
	}

	if len(store.sessions) != 1 {
		t.Fatalf("stored sessions = %d, want 1", len(store.sessions))
	}
	var stored database.CreateSessionParams
	for _, params := range store.sessions {
		stored = params
	}
	if stored.UserID != user.ID {
		t.Errorf("stored user ID = %d, want %d", stored.UserID, user.ID)
	}
	if string(stored.TokenHash) == cookie.Value {
		t.Error("stored token hash equals the raw cookie token")
	}
	if !bytes.Equal(stored.TokenHash, auth.HashSessionToken(cookie.Value)) {
		t.Error("stored token hash does not match the cookie token")
	}
	expiresAt := stored.ExpiresAt.Time
	if !expiresAt.After(time.Now().Add(auth.SessionTTL-time.Minute)) || expiresAt.After(time.Now().Add(auth.SessionTTL+time.Minute)) {
		t.Errorf("session expiry %v not about %v from now", expiresAt, auth.SessionTTL)
	}
	if store.expiredDeleted != 1 {
		t.Errorf("DeleteExpiredSessions calls = %d, want 1", store.expiredDeleted)
	}
}

func TestLoginPostInvalidCredentials(t *testing.T) {
	tests := []struct {
		name     string
		seedUser bool
		password string
	}{
		{name: "wrong password", seedUser: true, password: "wrong password"},
		{name: "unknown email", seedUser: false, password: testPassword},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := &fakeStore{}
			if tt.seedUser {
				store.seedUser(testUser(t, 1, "ada@example.com", "Ada Lovelace", roleRecruitee, testPassword))
			}
			router := testRouter(t, store)

			form := validLoginValues()
			form.Set("password", tt.password)
			rec := postForm(router, "/login", form)

			if rec.Code != http.StatusUnprocessableEntity {
				t.Fatalf("status = %d, want %d", rec.Code, http.StatusUnprocessableEntity)
			}
			if !strings.Contains(rec.Body.String(), invalidCredentialsMessage) {
				t.Errorf("response missing generic credentials message")
			}
			if findCookie(rec, sessionCookieName) != nil {
				t.Error("invalid login set a session cookie")
			}
			if len(store.sessions) != 0 {
				t.Errorf("CreateSession calls = %d, want 0", len(store.sessions))
			}
		})
	}
}

func TestLoginPostValidationErrors(t *testing.T) {
	store := &fakeStore{}
	router := testRouter(t, store)

	rec := postForm(router, "/login", url.Values{"email": {""}, "password": {""}})

	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusUnprocessableEntity)
	}
	body := rec.Body.String()
	for _, want := range []string{"Email is required.", "Password is required."} {
		if !strings.Contains(body, want) {
			t.Errorf("response missing %q", want)
		}
	}
	if len(store.sessions) != 0 {
		t.Errorf("CreateSession calls = %d, want 0", len(store.sessions))
	}
}

func TestLoginPostInternalErrors(t *testing.T) {
	t.Run("user lookup", func(t *testing.T) {
		store := &fakeStore{getUserErr: errors.New("db exploded")}
		router := testRouter(t, store)

		rec := postForm(router, "/login", validLoginValues())

		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusInternalServerError)
		}
		body := rec.Body.String()
		if !strings.Contains(body, "Something went wrong.") {
			t.Errorf("response missing generic error message")
		}
		if strings.Contains(body, "db exploded") {
			t.Errorf("response leaked internal error")
		}
	})

	t.Run("session create", func(t *testing.T) {
		store := &fakeStore{createSessionErr: errors.New("insert failed")}
		store.seedUser(testUser(t, 1, "ada@example.com", "Ada Lovelace", roleRecruitee, testPassword))
		router := testRouter(t, store)

		rec := postForm(router, "/login", validLoginValues())

		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusInternalServerError)
		}
		if findCookie(rec, sessionCookieName) != nil {
			t.Error("failed login set a session cookie")
		}
	})
}

func TestLoginReplacesExistingSession(t *testing.T) {
	store := &fakeStore{}
	user := testUser(t, 1, "ada@example.com", "Ada Lovelace", roleRecruitee, testPassword)
	oldToken := seedSession(t, store, user, time.Now().Add(auth.SessionTTL))
	router := testRouter(t, store)

	rec := postFormWithCookie(router, "/login", validLoginValues(), &http.Cookie{
		Name:  sessionCookieName,
		Value: oldToken,
	})

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusSeeOther)
	}
	cookie := findCookie(rec, sessionCookieName)
	if cookie == nil {
		t.Fatal("login response missing session cookie")
	}
	if cookie.Value == oldToken {
		t.Error("login reused the previous session token")
	}
	if _, exists := store.sessions[string(auth.HashSessionToken(oldToken))]; exists {
		t.Error("old session was not deleted")
	}
	if len(store.sessions) != 1 {
		t.Errorf("stored sessions = %d, want 1", len(store.sessions))
	}
	if len(store.deletedSessions) != 1 || !bytes.Equal(store.deletedSessions[0], auth.HashSessionToken(oldToken)) {
		t.Errorf("deleted sessions = %x, want old token hash", store.deletedSessions)
	}
}

func TestLoginSecureCookieInProduction(t *testing.T) {
	store := &fakeStore{}
	store.seedUser(testUser(t, 1, "ada@example.com", "Ada Lovelace", roleRecruitee, testPassword))
	app := testApplication(t, store)
	app.secureCookies = true
	gin.SetMode(gin.TestMode)

	rec := postForm(app.routes(), "/login", validLoginValues())

	cookie := findCookie(rec, sessionCookieName)
	if cookie == nil {
		t.Fatal("login response missing session cookie")
	}
	if !cookie.Secure {
		t.Error("session cookie is not Secure in production")
	}
}

func TestLogout(t *testing.T) {
	store := &fakeStore{}
	user := testUser(t, 1, "ada@example.com", "Ada Lovelace", roleRecruitee, testPassword)
	token := seedSession(t, store, user, time.Now().Add(auth.SessionTTL))
	router := testRouter(t, store)

	rec := postFormWithCookie(router, "/logout", url.Values{}, &http.Cookie{
		Name:  sessionCookieName,
		Value: token,
	})

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusSeeOther)
	}
	if loc := rec.Header().Get("Location"); loc != "/" {
		t.Errorf("Location = %q, want /", loc)
	}
	cookie := findCookie(rec, sessionCookieName)
	if cookie == nil {
		t.Fatal("logout response missing clearing cookie")
	}
	if cookie.Value != "" || cookie.MaxAge >= 0 {
		t.Errorf("clearing cookie = %+v, want empty value and negative MaxAge", cookie)
	}
	if len(store.sessions) != 0 {
		t.Errorf("stored sessions = %d, want 0", len(store.sessions))
	}
	if len(store.deletedSessions) != 1 || !bytes.Equal(store.deletedSessions[0], auth.HashSessionToken(token)) {
		t.Errorf("deleted sessions = %x, want session token hash", store.deletedSessions)
	}
}

func TestLogoutWithoutCookie(t *testing.T) {
	store := &fakeStore{}
	router := testRouter(t, store)

	rec := postForm(router, "/logout", url.Values{})

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusSeeOther)
	}
	if cookie := findCookie(rec, sessionCookieName); cookie == nil || cookie.MaxAge >= 0 {
		t.Errorf("clearing cookie = %+v, want cleared cookie", cookie)
	}
	if len(store.deletedSessions) != 0 {
		t.Errorf("DeleteSession calls = %d, want 0", len(store.deletedSessions))
	}
}

func TestLogoutInternalError(t *testing.T) {
	store := &fakeStore{deleteSessionErr: errors.New("delete failed")}
	user := testUser(t, 1, "ada@example.com", "Ada Lovelace", roleRecruitee, testPassword)
	token := seedSession(t, store, user, time.Now().Add(auth.SessionTTL))
	router := testRouter(t, store)

	rec := postFormWithCookie(router, "/logout", url.Values{}, &http.Cookie{
		Name:  sessionCookieName,
		Value: token,
	})

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusInternalServerError)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "Something went wrong.") {
		t.Errorf("response missing generic error message")
	}
	if strings.Contains(body, "delete failed") {
		t.Errorf("response leaked internal error")
	}
}

func TestLoadSessionAttachesUser(t *testing.T) {
	store := &fakeStore{}
	user := testUser(t, 1, "ada@example.com", "Ada Lovelace", roleRecruitee, testPassword)
	token := seedSession(t, store, user, time.Now().Add(auth.SessionTTL))
	router := testRouter(t, store)

	rec := getWithCookie(router, "/", &http.Cookie{Name: sessionCookieName, Value: token})

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "Ada Lovelace") {
		t.Errorf("logged-in page missing user name")
	}
	if !strings.Contains(body, `action="/logout"`) {
		t.Errorf("logged-in page missing logout form")
	}
	if strings.Contains(body, `href="/login"`) || strings.Contains(body, `href="/signup"`) {
		t.Errorf("logged-in page still shows login/signup links")
	}
}

func TestLoadSessionInvalidCookie(t *testing.T) {
	store := &fakeStore{}
	router := testRouter(t, store)

	rec := getWithCookie(router, "/", &http.Cookie{Name: sessionCookieName, Value: "bogus-token"})

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if !strings.Contains(rec.Body.String(), `href="/login"`) {
		t.Errorf("anonymous page missing login link")
	}
	cookie := findCookie(rec, sessionCookieName)
	if cookie == nil || cookie.Value != "" || cookie.MaxAge >= 0 {
		t.Errorf("clearing cookie = %+v, want cleared cookie", cookie)
	}
}

func TestLoadSessionExpiredCookie(t *testing.T) {
	store := &fakeStore{}
	user := testUser(t, 1, "ada@example.com", "Ada Lovelace", roleRecruitee, testPassword)
	token := seedSession(t, store, user, time.Now().Add(-time.Hour))
	router := testRouter(t, store)

	rec := getWithCookie(router, "/", &http.Cookie{Name: sessionCookieName, Value: token})

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	body := rec.Body.String()
	if strings.Contains(body, "Ada Lovelace") {
		t.Errorf("expired session still shows user name")
	}
	if !strings.Contains(body, `href="/login"`) {
		t.Errorf("anonymous page missing login link")
	}
	if cookie := findCookie(rec, sessionCookieName); cookie == nil || cookie.MaxAge >= 0 {
		t.Errorf("clearing cookie = %+v, want cleared cookie", cookie)
	}
}

func TestLoadSessionDBError(t *testing.T) {
	store := &fakeStore{sessionErr: errors.New("db down")}
	router := testRouter(t, store)

	rec := getWithCookie(router, "/", &http.Cookie{Name: sessionCookieName, Value: "some-token"})

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusInternalServerError)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "Something went wrong.") {
		t.Errorf("response missing generic error message")
	}
	if strings.Contains(body, "db down") {
		t.Errorf("response leaked internal error")
	}
}
