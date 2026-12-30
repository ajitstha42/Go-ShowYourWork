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

func TestListProjectsFeedShowsFirstMedia(t *testing.T) {
	store := &fakeStore{}
	created := pgtype.Timestamptz{Time: time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC), Valid: true}
	store.seedProject(database.GetProjectRow{
		ID: 5, Title: "Portfolio site", Description: "Line one\nLine two",
		CreatedAt: created, AuthorName: "Ada Lovelace",
	})
	store.seedMedia(database.Medium{ID: 7, ProjectID: 5, Kind: "image", Position: 0})
	store.seedMedia(database.Medium{ID: 8, ProjectID: 5, Kind: "image", Position: 1})
	router := testRouter(t, store)

	rec := getWithCookie(router, "/projects", nil)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `src="/media/7"`) {
		t.Error("feed card missing first media thumbnail")
	}
	if strings.Contains(body, `src="/media/8"`) {
		t.Error("feed card shows more than the first media item")
	}
	if !strings.Contains(body, "Line one Line two") {
		t.Error("feed card missing collapsed description excerpt")
	}
}

func TestListProjectsSearch(t *testing.T) {
	store := &fakeStore{}
	store.seedProject(database.GetProjectRow{
		ID: 5, Title: "Portfolio site", Description: "A small site.",
		AuthorName: "Ada Lovelace",
	})
	store.seedProject(database.GetProjectRow{
		ID: 6, Title: "CLI tool", Description: "Written in Go.",
		AuthorName: "Linus",
	})
	store.seedProject(database.GetProjectRow{
		ID: 7, Title: "Design system", Description: "Built by Grace.",
		AuthorName: "Grace Hopper",
	})
	router := testRouter(t, store)

	t.Run("matches title", func(t *testing.T) {
		rec := getWithCookie(router, "/projects?q=cli", nil)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
		}
		body := rec.Body.String()
		if !strings.Contains(body, "CLI tool") {
			t.Error("search results missing matching project")
		}
		if strings.Contains(body, "Portfolio site") || strings.Contains(body, "Design system") {
			t.Error("search results include non-matching projects")
		}
		if !strings.Contains(body, `value="cli"`) {
			t.Error("search input does not keep the query")
		}
	})

	t.Run("matches author", func(t *testing.T) {
		rec := getWithCookie(router, "/projects?q=grace", nil)

		body := rec.Body.String()
		if !strings.Contains(body, "Design system") {
			t.Error("author search missing matching project")
		}
		if strings.Contains(body, "CLI tool") {
			t.Error("author search includes non-matching project")
		}
	})

	t.Run("no matches shows empty state", func(t *testing.T) {
		rec := getWithCookie(router, "/projects?q=zzz", nil)

		body := rec.Body.String()
		if !strings.Contains(body, "No projects match your search.") {
			t.Error("empty search missing empty state")
		}
		if strings.Contains(body, `class="feed-card"`) {
			t.Error("empty search rendered cards")
		}
	})
}

func TestListProjectsPagination(t *testing.T) {
	store := &fakeStore{}
	base := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	for i := 0; i < feedPageSize+1; i++ {
		store.seedProject(database.GetProjectRow{
			ID:         int64(i + 1),
			Title:      "Project " + strings.Repeat("x", i+1),
			CreatedAt:  pgtype.Timestamptz{Time: base.Add(time.Duration(i) * time.Minute), Valid: true},
			AuthorName: "Ada Lovelace",
		})
	}
	router := testRouter(t, store)

	rec := getWithCookie(router, "/projects", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	body := rec.Body.String()
	if got := strings.Count(body, `class="feed-card"`); got != feedPageSize {
		t.Errorf("page 1 card count = %d, want %d", got, feedPageSize)
	}
	if !strings.Contains(body, `href="/projects?page=2"`) || !strings.Contains(body, `hx-get="/projects?page=2"`) {
		t.Error("page 1 missing Load more link")
	}

	rec = getWithCookie(router, "/projects?page=2", nil)
	body = rec.Body.String()
	if got := strings.Count(body, `class="feed-card"`); got != feedPageSize+1 {
		t.Errorf("page 2 card count = %d, want %d (cumulative)", got, feedPageSize+1)
	}
	if strings.Contains(body, `page=3`) {
		t.Error("last page still shows Load more")
	}

	rec = getWithCookie(router, "/projects?q=Project&page=1", nil)
	body = rec.Body.String()
	if !strings.Contains(body, "page=2&amp;q=Project") {
		t.Error("Load more URL does not preserve the search query")
	}
}

func TestListProjectsFeedUsesHtmx(t *testing.T) {
	router := testRouter(t, &fakeStore{})

	rec := getWithCookie(router, "/projects", nil)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`src="/static/js/htmx.min.js"`,
		`hx-get="/projects"`,
		`hx-target="#feed-results"`,
		`hx-select="#feed-results"`,
		`id="feed-results"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("projects page missing %q", want)
		}
	}

	rec = getWithCookie(router, "/static/js/htmx.min.js", nil)
	if rec.Code != http.StatusOK {
		t.Errorf("htmx asset status = %d, want %d", rec.Code, http.StatusOK)
	}
}

func TestExcerpt(t *testing.T) {
	tests := []struct {
		name string
		in   string
		max  int
		want string
	}{
		{"short", "  hello \n\n world  ", 20, "hello world"},
		{"exact length", "abcdef", 6, "abcdef"},
		{"truncated", "abcdefghij", 5, "abcde…"},
		{"zero max", "hello", 0, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := excerpt(tt.in, tt.max); got != tt.want {
				t.Errorf("excerpt(%q, %d) = %q, want %q", tt.in, tt.max, got, tt.want)
			}
		})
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

func seedProjectWithDescription(store *fakeStore, projectID, ownerID int64) {
	store.seedProject(database.GetProjectRow{
		ID:          projectID,
		UserID:      ownerID,
		Title:       "Portfolio site",
		Description: "Original description",
		AuthorName:  "Ada Lovelace",
	})
}

func TestEditProjectFormAccess(t *testing.T) {
	t.Run("anonymous redirected to login", func(t *testing.T) {
		store := &fakeStore{}
		seedProjectWithDescription(store, 5, 42)
		router := testRouter(t, store)

		rec := getWithCookie(router, "/projects/5/edit", nil)

		if rec.Code != http.StatusSeeOther {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusSeeOther)
		}
		if loc := rec.Header().Get("Location"); loc != "/login" {
			t.Errorf("Location = %q, want /login", loc)
		}
	})

	t.Run("recruiter forbidden", func(t *testing.T) {
		store := &fakeStore{}
		seedProjectWithDescription(store, 5, 42)
		router := testRouter(t, store)

		rec := getWithCookie(router, "/projects/5/edit", recruiterSession(t, store))

		if rec.Code != http.StatusForbidden {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusForbidden)
		}
	})

	t.Run("non-owner recruitee forbidden", func(t *testing.T) {
		store := &fakeStore{}
		seedProjectWithDescription(store, 5, 42)
		router := testRouter(t, store)

		rec := getWithCookie(router, "/projects/5/edit", recruiteeSession(t, store, 2))

		if rec.Code != http.StatusForbidden {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusForbidden)
		}
	})

	t.Run("unknown project not found", func(t *testing.T) {
		store := &fakeStore{}
		router := testRouter(t, store)

		rec := getWithCookie(router, "/projects/999/edit", recruiteeSession(t, store, 42))

		if rec.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusNotFound)
		}
	})

	t.Run("owner sees prefilled form", func(t *testing.T) {
		store := &fakeStore{}
		seedProjectWithDescription(store, 5, 42)
		router := testRouter(t, store)

		rec := getWithCookie(router, "/projects/5/edit", recruiteeSession(t, store, 42))

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
		}
		body := rec.Body.String()
		for _, want := range []string{
			`action="/projects/5/edit"`,
			`value="Portfolio site"`,
			"Original description",
			`href="/projects/5"`,
		} {
			if !strings.Contains(body, want) {
				t.Errorf("edit form missing %q", want)
			}
		}
	})
}

func TestUpdateProjectValid(t *testing.T) {
	store := &fakeStore{}
	seedProjectWithDescription(store, 5, 42)
	router := testRouter(t, store)

	rec := postFormWithCookie(router, "/projects/5/edit", url.Values{
		"title":       {"  Updated title  "},
		"description": {"  Updated description  "},
	}, recruiteeSession(t, store, 42))

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusSeeOther)
	}
	if loc := rec.Header().Get("Location"); loc != "/projects/5" {
		t.Errorf("Location = %q, want /projects/5", loc)
	}
	if len(store.updatedProjects) != 1 {
		t.Fatalf("UpdateProject calls = %d, want 1", len(store.updatedProjects))
	}
	arg := store.updatedProjects[0]
	if arg.ID != 5 || arg.UserID != 42 {
		t.Errorf("IDs = (%d, %d), want (5, 42)", arg.ID, arg.UserID)
	}
	if arg.Title != "Updated title" {
		t.Errorf("Title = %q, want trimmed title", arg.Title)
	}
	if arg.Description != "Updated description" {
		t.Errorf("Description = %q, want trimmed description", arg.Description)
	}
}

func TestUpdateProjectValidationErrors(t *testing.T) {
	store := &fakeStore{}
	seedProjectWithDescription(store, 5, 42)
	router := testRouter(t, store)

	rec := postFormWithCookie(router, "/projects/5/edit", url.Values{
		"title":       {"   "},
		"description": {"Keep this description"},
	}, recruiteeSession(t, store, 42))

	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusUnprocessableEntity)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "Title is required.") {
		t.Error("response missing title error")
	}
	if !strings.Contains(body, "Keep this description") {
		t.Error("response lost the submitted description")
	}
	if len(store.updatedProjects) != 0 {
		t.Errorf("UpdateProject calls = %d, want 0", len(store.updatedProjects))
	}
}

func TestUpdateProjectForbiddenAndErrors(t *testing.T) {
	t.Run("non-owner forbidden", func(t *testing.T) {
		store := &fakeStore{}
		seedProjectWithDescription(store, 5, 42)
		router := testRouter(t, store)

		rec := postFormWithCookie(router, "/projects/5/edit", validProjectValues(), recruiteeSession(t, store, 2))

		if rec.Code != http.StatusForbidden {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusForbidden)
		}
		if len(store.updatedProjects) != 0 {
			t.Errorf("UpdateProject calls = %d, want 0", len(store.updatedProjects))
		}
	})

	t.Run("database error", func(t *testing.T) {
		store := &fakeStore{updateProjectErr: errors.New("db exploded")}
		seedProjectWithDescription(store, 5, 42)
		router := testRouter(t, store)

		rec := postFormWithCookie(router, "/projects/5/edit", validProjectValues(), recruiteeSession(t, store, 42))

		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusInternalServerError)
		}
		if strings.Contains(rec.Body.String(), "db exploded") {
			t.Error("response leaked internal error")
		}
	})
}

func TestDeleteProject(t *testing.T) {
	store := &fakeStore{}
	seedProjectWithDescription(store, 5, 42)
	store.seedMedia(database.Medium{ID: 1, ProjectID: 5, Kind: "image", StorageKey: "projects/5/a.png"})
	store.seedMedia(database.Medium{ID: 2, ProjectID: 5, Kind: "video", StorageKey: "projects/5/b.mp4"})
	media := &fakeMediaStore{objects: map[string][]byte{"projects/5/a.png": []byte("a"), "projects/5/b.mp4": []byte("b")}}
	router := testRouterWithMedia(t, store, media)

	rec := postFormWithCookie(router, "/projects/5/delete", url.Values{}, recruiteeSession(t, store, 42))

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusSeeOther)
	}
	if loc := rec.Header().Get("Location"); loc != "/projects" {
		t.Errorf("Location = %q, want /projects", loc)
	}
	if len(store.deletedProjects) != 1 || store.deletedProjects[0].ID != 5 || store.deletedProjects[0].UserID != 42 {
		t.Errorf("DeleteProject calls = %+v, want ID 5 user 42", store.deletedProjects)
	}
	if len(media.objects) != 0 {
		t.Errorf("media objects left in store: %v", media.objects)
	}
	if len(media.deleted) != 2 {
		t.Errorf("deleted objects = %v, want 2", media.deleted)
	}
	if len(store.media) != 0 {
		t.Errorf("media rows left: %v", store.media)
	}
}

func TestDeleteProjectAccessAndErrors(t *testing.T) {
	t.Run("non-owner forbidden", func(t *testing.T) {
		store := &fakeStore{}
		seedProjectWithDescription(store, 5, 42)
		media := &fakeMediaStore{}
		router := testRouterWithMedia(t, store, media)

		rec := postFormWithCookie(router, "/projects/5/delete", url.Values{}, recruiteeSession(t, store, 2))

		if rec.Code != http.StatusForbidden {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusForbidden)
		}
		if len(store.deletedProjects) != 0 {
			t.Errorf("DeleteProject calls = %d, want 0", len(store.deletedProjects))
		}
	})

	t.Run("anonymous redirected", func(t *testing.T) {
		store := &fakeStore{}
		seedProjectWithDescription(store, 5, 42)
		router := testRouterWithMedia(t, store, &fakeMediaStore{})

		rec := postForm(router, "/projects/5/delete", url.Values{})

		if rec.Code != http.StatusSeeOther {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusSeeOther)
		}
		if loc := rec.Header().Get("Location"); loc != "/login" {
			t.Errorf("Location = %q, want /login", loc)
		}
	})

	t.Run("storage delete failure still completes", func(t *testing.T) {
		store := &fakeStore{}
		seedProjectWithDescription(store, 5, 42)
		store.seedMedia(database.Medium{ID: 1, ProjectID: 5, Kind: "image", StorageKey: "projects/5/a.png"})
		media := &fakeMediaStore{deleteErr: errors.New("s3 down")}
		router := testRouterWithMedia(t, store, media)

		rec := postFormWithCookie(router, "/projects/5/delete", url.Values{}, recruiteeSession(t, store, 42))

		if rec.Code != http.StatusSeeOther {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusSeeOther)
		}
		if len(store.deletedProjects) != 1 {
			t.Errorf("DeleteProject calls = %d, want 1", len(store.deletedProjects))
		}
	})

	t.Run("database error keeps media", func(t *testing.T) {
		store := &fakeStore{deleteProjectErr: errors.New("db exploded")}
		seedProjectWithDescription(store, 5, 42)
		store.seedMedia(database.Medium{ID: 1, ProjectID: 5, Kind: "image", StorageKey: "projects/5/a.png"})
		media := &fakeMediaStore{objects: map[string][]byte{"projects/5/a.png": []byte("a")}}
		router := testRouterWithMedia(t, store, media)

		rec := postFormWithCookie(router, "/projects/5/delete", url.Values{}, recruiteeSession(t, store, 42))

		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusInternalServerError)
		}
		if len(media.deleted) != 0 {
			t.Errorf("media deleted despite failed DB delete: %v", media.deleted)
		}
	})
}
