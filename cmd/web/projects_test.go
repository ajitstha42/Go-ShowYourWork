package main

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/ajitstha42/go-showyourwork/internal/auth"
	"github.com/ajitstha42/go-showyourwork/internal/database"
)

func recruiteeSession(t *testing.T, store *fakeStore, id int64) *http.Cookie {
	t.Helper()
	user := testUser(t, id, "ada@example.com", "Ada Lovelace", roleRecruitee, testPassword)
	token := seedSession(t, store, user, time.Now().Add(auth.SessionTTL))
	return &http.Cookie{Name: sessionCookieName, Value: token}
}

func recruiterSession(t *testing.T, store *fakeStore) *http.Cookie {
	t.Helper()
	user := testUser(t, 99, "grace@example.com", "Grace Hopper", roleRecruiter, testPassword)
	token := seedSession(t, store, user, time.Now().Add(auth.SessionTTL))
	return &http.Cookie{Name: sessionCookieName, Value: token}
}

func validProjectValues() url.Values {
	return url.Values{
		"title":       {"Portfolio site"},
		"description": {"A small site built with Go and htmx."},
	}
}

func TestNewProjectFormAccess(t *testing.T) {
	t.Run("anonymous redirected to login", func(t *testing.T) {
		router := testRouter(t, &fakeStore{})

		rec := getWithCookie(router, "/projects/new", nil)

		if rec.Code != http.StatusSeeOther {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusSeeOther)
		}
		if loc := rec.Header().Get("Location"); loc != "/login" {
			t.Errorf("Location = %q, want /login", loc)
		}
	})

	t.Run("recruiter forbidden", func(t *testing.T) {
		store := &fakeStore{}
		router := testRouter(t, store)

		rec := getWithCookie(router, "/projects/new", recruiterSession(t, store))

		if rec.Code != http.StatusForbidden {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusForbidden)
		}
	})

	t.Run("recruitee sees form", func(t *testing.T) {
		store := &fakeStore{}
		router := testRouter(t, store)

		rec := getWithCookie(router, "/projects/new", recruiteeSession(t, store, 1))

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
		}
		body := rec.Body.String()
		for _, want := range []string{`action="/projects"`, `name="title"`, `name="description"`} {
			if !strings.Contains(body, want) {
				t.Errorf("new project form missing %q", want)
			}
		}
	})
}

func TestCreateProjectValid(t *testing.T) {
	store := &fakeStore{}
	router := testRouter(t, store)

	rec := postFormWithCookie(router, "/projects", url.Values{
		"title":       {"  Portfolio site  "},
		"description": {"  Built with Go.  "},
	}, recruiteeSession(t, store, 42))

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusSeeOther)
	}
	if loc := rec.Header().Get("Location"); loc != "/projects/1" {
		t.Errorf("Location = %q, want /projects/1", loc)
	}
	if len(store.createdProjects) != 1 {
		t.Fatalf("CreateProject calls = %d, want 1", len(store.createdProjects))
	}
	arg := store.createdProjects[0]
	if arg.UserID != 42 {
		t.Errorf("UserID = %d, want 42", arg.UserID)
	}
	if arg.Title != "Portfolio site" {
		t.Errorf("Title = %q, want trimmed title", arg.Title)
	}
	if arg.Description != "Built with Go." {
		t.Errorf("Description = %q, want trimmed description", arg.Description)
	}
}

func TestCreateProjectForbiddenForRecruiter(t *testing.T) {
	store := &fakeStore{}
	router := testRouter(t, store)

	rec := postFormWithCookie(router, "/projects", validProjectValues(), recruiterSession(t, store))

	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusForbidden)
	}
	if len(store.createdProjects) != 0 {
		t.Errorf("CreateProject calls = %d, want 0", len(store.createdProjects))
	}
}

func TestCreateProjectValidationErrors(t *testing.T) {
	tests := []struct {
		name      string
		form      url.Values
		wantError string
	}{
		{
			name:      "missing title",
			form:      url.Values{"title": {"   "}, "description": {"Some text"}},
			wantError: "Title is required.",
		},
		{
			name:      "title too long",
			form:      url.Values{"title": {strings.Repeat("a", maxTitleLen+1)}},
			wantError: "Title must be 120 characters or fewer.",
		},
		{
			name: "description too long",
			form: url.Values{
				"title":       {"Portfolio"},
				"description": {strings.Repeat("a", maxDescriptionLen+1)},
			},
			wantError: "Description must be 5000 characters or fewer.",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := &fakeStore{}
			router := testRouter(t, store)

			rec := postFormWithCookie(router, "/projects", tt.form, recruiteeSession(t, store, 1))

			if rec.Code != http.StatusUnprocessableEntity {
				t.Fatalf("status = %d, want %d", rec.Code, http.StatusUnprocessableEntity)
			}
			if !strings.Contains(rec.Body.String(), tt.wantError) {
				t.Errorf("response missing %q", tt.wantError)
			}
			if len(store.createdProjects) != 0 {
				t.Errorf("CreateProject calls = %d, want 0", len(store.createdProjects))
			}
		})
	}
}

func TestCreateProjectValidationKeepsInput(t *testing.T) {
	store := &fakeStore{}
	router := testRouter(t, store)

	rec := postFormWithCookie(router, "/projects", url.Values{
		"title":       {""},
		"description": {"Keep this description"},
	}, recruiteeSession(t, store, 1))

	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusUnprocessableEntity)
	}
	if !strings.Contains(rec.Body.String(), "Keep this description") {
		t.Error("response lost the submitted description")
	}
}

func TestCreateProjectInternalError(t *testing.T) {
	store := &fakeStore{createProjectErr: errors.New("db exploded")}
	router := testRouter(t, store)

	rec := postFormWithCookie(router, "/projects", validProjectValues(), recruiteeSession(t, store, 1))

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
}

func TestListProjects(t *testing.T) {
	store := &fakeStore{}
	created := pgtype.Timestamptz{Time: time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC), Valid: true}
	store.seedProject(database.GetProjectRow{
		ID: 5, Title: "Portfolio site", Description: "A small site.",
		CreatedAt: created, AuthorName: "Ada Lovelace",
	})
	store.seedProject(database.GetProjectRow{
		ID: 6, Title: "CLI tool", Description: "",
		CreatedAt: created, AuthorName: "Linus",
	})
	router := testRouter(t, store)

	rec := getWithCookie(router, "/projects", nil)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`href="/projects/5"`, "Portfolio site", "Ada Lovelace",
		`href="/projects/6"`, "CLI tool", "Linus",
		"Dec 30, 2026",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("projects list missing %q", want)
		}
	}
	if strings.Contains(body, `href="/projects/new"`) {
		t.Error("anonymous projects list shows the new-project link")
	}
}

func TestListProjectsNewLinkByRole(t *testing.T) {
	t.Run("recruitee sees new-project link", func(t *testing.T) {
		store := &fakeStore{}
		router := testRouter(t, store)

		rec := getWithCookie(router, "/projects", recruiteeSession(t, store, 1))

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
		}
		if !strings.Contains(rec.Body.String(), `href="/projects/new"`) {
			t.Error("recruitee projects list missing new-project link")
		}
	})

	t.Run("recruiter does not see new-project link", func(t *testing.T) {
		store := &fakeStore{}
		router := testRouter(t, store)

		rec := getWithCookie(router, "/projects", recruiterSession(t, store))

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
		}
		if strings.Contains(rec.Body.String(), `href="/projects/new"`) {
			t.Error("recruiter projects list shows new-project link")
		}
	})
}

func TestListProjectsEmpty(t *testing.T) {
	router := testRouter(t, &fakeStore{})

	rec := getWithCookie(router, "/projects", nil)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if !strings.Contains(rec.Body.String(), "No projects yet.") {
		t.Error("empty projects list missing empty state")
	}
}

func TestListProjectsDBError(t *testing.T) {
	router := testRouter(t, &fakeStore{listProjectsErr: errors.New("db exploded")})

	rec := getWithCookie(router, "/projects", nil)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusInternalServerError)
	}
	if strings.Contains(rec.Body.String(), "db exploded") {
		t.Errorf("response leaked internal error")
	}
}

func TestViewProject(t *testing.T) {
	store := &fakeStore{}
	store.seedProject(database.GetProjectRow{
		ID:          5,
		UserID:      1,
		Title:       "Portfolio site",
		Description: "Line one\nLine two",
		CreatedAt:   pgtype.Timestamptz{Time: time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC), Valid: true},
		AuthorName:  "Ada Lovelace",
	})
	router := testRouter(t, store)

	rec := getWithCookie(router, "/projects/5", nil)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	body := rec.Body.String()
	for _, want := range []string{"Portfolio site", "Ada Lovelace", "Line one", "Line two", "Dec 30, 2026"} {
		if !strings.Contains(body, want) {
			t.Errorf("project page missing %q", want)
		}
	}
}

func TestViewProjectNotFound(t *testing.T) {
	router := testRouter(t, &fakeStore{})

	for _, path := range []string{"/projects/999", "/projects/not-a-number"} {
		rec := getWithCookie(router, path, nil)

		if rec.Code != http.StatusNotFound {
			t.Errorf("GET %s status = %d, want %d", path, rec.Code, http.StatusNotFound)
		}
	}
}

func TestViewProjectDBError(t *testing.T) {
	router := testRouter(t, &fakeStore{getProjectErr: errors.New("db exploded")})

	rec := getWithCookie(router, "/projects/5", nil)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusInternalServerError)
	}
	if strings.Contains(rec.Body.String(), "db exploded") {
		t.Errorf("response leaked internal error")
	}
}

func TestValidateProjectAllowsEmptyDescription(t *testing.T) {
	form := projectForm{Title: "Portfolio"}
	if errs := validateProject(form); len(errs) != 0 {
		t.Errorf("errors = %v, want none", errs)
	}
}
