package main

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/ajitstha42/go-showyourwork/internal/auth"
)

func roleTestRouter(app *application) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(app.loadSession)
	r.GET("/recruitee-only", app.requireRole(roleRecruitee), func(c *gin.Context) {
		c.String(http.StatusOK, "allowed")
	})
	return r
}

func TestAccountRequiresAuth(t *testing.T) {
	store := &fakeStore{}
	router := testRouter(t, store)

	rec := getWithCookie(router, "/account", nil)

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusSeeOther)
	}
	if loc := rec.Header().Get("Location"); loc != "/login" {
		t.Errorf("Location = %q, want /login", loc)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", cc)
	}
	if strings.Contains(rec.Body.String(), "Your account") {
		t.Error("account page rendered for anonymous request")
	}
}

func TestAccountRequiresAuthWithInvalidCookie(t *testing.T) {
	store := &fakeStore{}
	router := testRouter(t, store)

	rec := getWithCookie(router, "/account", &http.Cookie{
		Name:  sessionCookieName,
		Value: "bogus-token",
	})

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusSeeOther)
	}
	if loc := rec.Header().Get("Location"); loc != "/login" {
		t.Errorf("Location = %q, want /login", loc)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", cc)
	}
	if cookie := findCookie(rec, sessionCookieName); cookie == nil || cookie.MaxAge >= 0 {
		t.Errorf("clearing cookie = %+v, want cleared cookie", cookie)
	}
}

func TestAccountLoggedIn(t *testing.T) {
	store := &fakeStore{}
	user := testUser(t, 1, "ada@example.com", "Ada Lovelace", roleRecruitee, testPassword)
	token := seedSession(t, store, user, time.Now().Add(auth.SessionTTL))
	router := testRouter(t, store)

	rec := getWithCookie(router, "/account", &http.Cookie{
		Name:  sessionCookieName,
		Value: token,
	})

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", cc)
	}
	body := rec.Body.String()
	for _, want := range []string{
		"Your account",
		"Ada Lovelace",
		"ada@example.com",
		roleRecruitee,
		`href="/account"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("account page missing %q", want)
		}
	}
}

func TestRequireRole(t *testing.T) {
	tests := []struct {
		name       string
		role       string // empty means anonymous
		wantStatus int
		wantBody   string
		wantDeny   string
	}{
		{
			name:       "matching role allowed",
			role:       roleRecruitee,
			wantStatus: http.StatusOK,
			wantBody:   "allowed",
		},
		{
			name:       "other role forbidden",
			role:       roleRecruiter,
			wantStatus: http.StatusForbidden,
			wantBody:   "Forbidden",
			wantDeny:   "allowed",
		},
		{
			name:       "anonymous redirected",
			wantStatus: http.StatusSeeOther,
			wantDeny:   "allowed",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := &fakeStore{}
			app := testApplication(t, store)
			router := roleTestRouter(app)

			var cookie *http.Cookie
			if tt.role != "" {
				user := testUser(t, 1, "user@example.com", "Test User", tt.role, testPassword)
				token := seedSession(t, store, user, time.Now().Add(auth.SessionTTL))
				cookie = &http.Cookie{Name: sessionCookieName, Value: token}
			}

			rec := getWithCookie(router, "/recruitee-only", cookie)

			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
			if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
				t.Errorf("Cache-Control = %q, want no-store", cc)
			}
			if tt.wantBody != "" && !strings.Contains(rec.Body.String(), tt.wantBody) {
				t.Errorf("body missing %q", tt.wantBody)
			}
			if tt.wantDeny != "" && strings.Contains(rec.Body.String(), tt.wantDeny) {
				t.Errorf("body unexpectedly contains %q", tt.wantDeny)
			}
			if tt.role == "" {
				if loc := rec.Header().Get("Location"); loc != "/login" {
					t.Errorf("Location = %q, want /login", loc)
				}
			}
		})
	}
}

func TestRequireProjectOwner(t *testing.T) {
	tests := []struct {
		name        string
		userID      int64 // 0 means anonymous
		seedProject bool
		projectID   string
		wantStatus  int
		wantBody    string
		wantLoc     string
	}{
		{name: "owner allowed", userID: 42, seedProject: true, projectID: "5", wantStatus: http.StatusOK, wantBody: "Portfolio site"},
		{name: "non-owner forbidden", userID: 2, seedProject: true, projectID: "5", wantStatus: http.StatusForbidden, wantBody: "Forbidden"},
		{name: "unknown project not found", userID: 42, seedProject: false, projectID: "5", wantStatus: http.StatusNotFound},
		{name: "non-numeric id not found", userID: 42, seedProject: false, projectID: "abc", wantStatus: http.StatusNotFound},
		{name: "anonymous redirected", userID: 0, seedProject: true, projectID: "5", wantStatus: http.StatusSeeOther, wantLoc: "/login"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := &fakeStore{}
			if tt.seedProject {
				seedOwnedProject(store, 5, 42)
			}
			app := testApplication(t, store)

			gin.SetMode(gin.TestMode)
			r := gin.New()
			r.Use(app.loadSession)
			r.GET("/projects/:id/edit", app.requireRole(roleRecruitee), app.requireProjectOwner, func(c *gin.Context) {
				project, ok := currentProject(c)
				if !ok {
					c.String(http.StatusInternalServerError, "project missing from context")
					return
				}
				c.String(http.StatusOK, project.Title)
			})

			var cookie *http.Cookie
			if tt.userID != 0 {
				user := testUser(t, tt.userID, "user@example.com", "Test User", roleRecruitee, testPassword)
				token := seedSession(t, store, user, time.Now().Add(auth.SessionTTL))
				cookie = &http.Cookie{Name: sessionCookieName, Value: token}
			}

			rec := getWithCookie(r, "/projects/"+tt.projectID+"/edit", cookie)

			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
			if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
				t.Errorf("Cache-Control = %q, want no-store", cc)
			}
			if tt.wantBody != "" && !strings.Contains(rec.Body.String(), tt.wantBody) {
				t.Errorf("body missing %q", tt.wantBody)
			}
			if tt.wantLoc != "" {
				if loc := rec.Header().Get("Location"); loc != tt.wantLoc {
					t.Errorf("Location = %q, want %q", loc, tt.wantLoc)
				}
			}
		})
	}
}
