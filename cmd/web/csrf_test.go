package main

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

const testCSRFToken = "test-csrf-token"

func csrfCookie() *http.Cookie {
	return &http.Cookie{Name: csrfCookieName, Value: testCSRFToken}
}

// rawPostForm posts form without any helper-added CSRF token or cookie.
func rawPostForm(router http.Handler, path string, form url.Values, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for _, cookie := range cookies {
		if cookie != nil {
			req.AddCookie(cookie)
		}
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func TestCSRFSetsTokenOnSafeRequest(t *testing.T) {
	router := testRouter(t, &fakeStore{})

	rec := getWithCookie(router, "/login", nil)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	var cookie *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == csrfCookieName {
			cookie = c
		}
	}
	if cookie == nil {
		t.Fatal("GET /login did not set a csrf_token cookie")
	}
	if len(cookie.Value) < 32 {
		t.Errorf("csrf token %q too short", cookie.Value)
	}
	if !cookie.HttpOnly {
		t.Error("csrf cookie is not HttpOnly")
	}
	if cookie.SameSite != http.SameSiteLaxMode {
		t.Errorf("csrf cookie SameSite = %v, want Lax", cookie.SameSite)
	}
	if !strings.Contains(rec.Body.String(), `name="csrf_token" value="`+cookie.Value+`"`) {
		t.Error("login form hidden input does not carry the cookie token")
	}
}

func TestCSRFReusesExistingCookie(t *testing.T) {
	router := testRouter(t, &fakeStore{})

	rec := getWithCookie(router, "/login", csrfCookie())

	for _, c := range rec.Result().Cookies() {
		if c.Name == csrfCookieName {
			t.Error("existing csrf cookie was overwritten")
		}
	}
	if !strings.Contains(rec.Body.String(), `value="`+testCSRFToken+`"`) {
		t.Error("form does not render existing csrf token")
	}
}

func TestCSRFRejectsBadPosts(t *testing.T) {
	tests := []struct {
		name    string
		cookies []*http.Cookie
		token   string
	}{
		{name: "missing cookie", cookies: nil, token: testCSRFToken},
		{name: "missing form token", cookies: []*http.Cookie{csrfCookie()}, token: ""},
		{name: "wrong form token", cookies: []*http.Cookie{csrfCookie()}, token: "wrong-token"},
		{name: "cookie and form mismatch", cookies: []*http.Cookie{{Name: csrfCookieName, Value: "other"}}, token: testCSRFToken},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			router := testRouter(t, &fakeStore{})
			form := validSignupValues()
			if tt.token != "" {
				form.Set(csrfFieldName, tt.token)
			}

			rec := rawPostForm(router, "/signup", form, tt.cookies...)

			if rec.Code != http.StatusForbidden {
				t.Fatalf("status = %d, want %d", rec.Code, http.StatusForbidden)
			}
		})
	}
}

func TestCSRFAcceptsValidFormToken(t *testing.T) {
	store := &fakeStore{}
	router := testRouter(t, store)
	form := validSignupValues()
	form.Set(csrfFieldName, testCSRFToken)

	rec := rawPostForm(router, "/signup", form, csrfCookie())

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusSeeOther)
	}
	if len(store.created) != 1 {
		t.Errorf("CreateUser calls = %d, want 1", len(store.created))
	}
}

func TestCSRFAcceptsHeaderToken(t *testing.T) {
	store := &fakeStore{}
	router := testRouter(t, store)

	req := httptest.NewRequest(http.MethodPost, "/signup", strings.NewReader(validSignupValues().Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set(csrfHeaderName, testCSRFToken)
	req.AddCookie(csrfCookie())
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusSeeOther)
	}
}

func TestCSRFRejectsOversizedFormBody(t *testing.T) {
	router := testRouter(t, &fakeStore{})
	body := "name=" + strings.Repeat("a", maxFormBytes+1024)

	req := httptest.NewRequest(http.MethodPost, "/signup", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(csrfCookie())
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusRequestEntityTooLarge)
	}
}

func TestUploadCSRFRejectsBadToken(t *testing.T) {
	store := &fakeStore{}
	seedOwnedProject(store, 5, 42)
	media := &fakeMediaStore{}
	router := testRouterWithMedia(t, store, media)

	body := &bytes.Buffer{}
	mw := multipart.NewWriter(body)
	// No csrf_token field at all.
	fw, err := mw.CreateFormFile("media", "pic.png")
	if err != nil {
		t.Fatalf("CreateFormFile: %v", err)
	}
	if _, err := fw.Write(pngBytes(0)); err != nil {
		t.Fatalf("write file: %v", err)
	}
	if err := mw.Close(); err != nil {
		t.Fatalf("close writer: %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, "/projects/5/media", body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.AddCookie(recruiteeSession(t, store, 42))
	req.AddCookie(csrfCookie())
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusForbidden)
	}
	if len(media.puts) != 0 {
		t.Errorf("media puts = %d, want 0", len(media.puts))
	}
}

func TestCSRFFormsIncludeHiddenToken(t *testing.T) {
	t.Run("anonymous pages", func(t *testing.T) {
		router := testRouter(t, &fakeStore{})
		for _, path := range []string{"/login", "/signup"} {
			body := getWithCookie(router, path, nil).Body.String()
			if !strings.Contains(body, `name="csrf_token"`) {
				t.Errorf("GET %s missing hidden csrf field", path)
			}
		}
	})

	t.Run("authenticated recruitee pages", func(t *testing.T) {
		store := &fakeStore{}
		seedOwnedProject(store, 5, 42)
		router := testRouter(t, store)
		cookie := recruiteeSession(t, store, 42)

		for _, path := range []string{"/projects/new", "/projects/5", "/projects/5/edit"} {
			body := getWithCookie(router, path, cookie).Body.String()
			if !strings.Contains(body, `name="csrf_token"`) {
				t.Errorf("GET %s missing hidden csrf field", path)
			}
			if !strings.Contains(body, `action="/logout"`) {
				t.Errorf("GET %s missing logout form", path)
			}
		}
	})
}
