package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"

	"github.com/ajitstha42/go-showyourwork/internal/database"
)

type fakeStore struct {
	pingErr   error
	createErr error
	created   []database.CreateUserParams

	users      map[string]database.GetUserByEmailRow
	usersByID  map[int64]database.GetUserByEmailRow
	getUserErr error

	sessions         map[string]database.CreateSessionParams
	createSessionErr error
	sessionErr       error
	deleteSessionErr error
	deletedSessions  [][]byte
	expiredDeleted   int

	projects         map[int64]database.GetProjectRow
	createdProjects  []database.CreateProjectParams
	createProjectErr error
	listProjectsErr  error
	getProjectErr    error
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

func (f *fakeStore) seedUser(user database.GetUserByEmailRow) {
	if f.users == nil {
		f.users = make(map[string]database.GetUserByEmailRow)
	}
	if f.usersByID == nil {
		f.usersByID = make(map[int64]database.GetUserByEmailRow)
	}
	f.users[user.Email] = user
	f.usersByID[user.ID] = user
}

func (f *fakeStore) GetUserByEmail(_ context.Context, email string) (database.GetUserByEmailRow, error) {
	if f.getUserErr != nil {
		return database.GetUserByEmailRow{}, f.getUserErr
	}
	user, ok := f.users[email]
	if !ok {
		return database.GetUserByEmailRow{}, pgx.ErrNoRows
	}
	return user, nil
}

func (f *fakeStore) CreateSession(_ context.Context, arg database.CreateSessionParams) error {
	if f.createSessionErr != nil {
		return f.createSessionErr
	}
	if f.sessions == nil {
		f.sessions = make(map[string]database.CreateSessionParams)
	}
	f.sessions[string(arg.TokenHash)] = arg
	return nil
}

func (f *fakeStore) GetSessionUser(_ context.Context, tokenHash []byte) (database.GetSessionUserRow, error) {
	if f.sessionErr != nil {
		return database.GetSessionUserRow{}, f.sessionErr
	}
	sess, ok := f.sessions[string(tokenHash)]
	if !ok {
		return database.GetSessionUserRow{}, pgx.ErrNoRows
	}
	if !sess.ExpiresAt.Valid || !sess.ExpiresAt.Time.After(time.Now()) {
		return database.GetSessionUserRow{}, pgx.ErrNoRows
	}
	user, ok := f.usersByID[sess.UserID]
	if !ok {
		return database.GetSessionUserRow{}, pgx.ErrNoRows
	}
	return database.GetSessionUserRow{
		ID:    user.ID,
		Email: user.Email,
		Name:  user.Name,
		Role:  user.Role,
	}, nil
}

func (f *fakeStore) DeleteSession(_ context.Context, tokenHash []byte) error {
	if f.deleteSessionErr != nil {
		return f.deleteSessionErr
	}
	delete(f.sessions, string(tokenHash))
	f.deletedSessions = append(f.deletedSessions, append([]byte(nil), tokenHash...))
	return nil
}

func (f *fakeStore) DeleteExpiredSessions(context.Context) error {
	f.expiredDeleted++
	return nil
}

func (f *fakeStore) seedProject(project database.GetProjectRow) {
	if f.projects == nil {
		f.projects = make(map[int64]database.GetProjectRow)
	}
	f.projects[project.ID] = project
}

func (f *fakeStore) CreateProject(_ context.Context, arg database.CreateProjectParams) (database.Project, error) {
	if f.createProjectErr != nil {
		return database.Project{}, f.createProjectErr
	}
	f.createdProjects = append(f.createdProjects, arg)
	return database.Project{
		ID:          int64(len(f.createdProjects)),
		UserID:      arg.UserID,
		Title:       arg.Title,
		Description: arg.Description,
	}, nil
}

func (f *fakeStore) GetProject(_ context.Context, id int64) (database.GetProjectRow, error) {
	if f.getProjectErr != nil {
		return database.GetProjectRow{}, f.getProjectErr
	}
	project, ok := f.projects[id]
	if !ok {
		return database.GetProjectRow{}, pgx.ErrNoRows
	}
	return project, nil
}

func (f *fakeStore) ListProjects(context.Context) ([]database.ListProjectsRow, error) {
	if f.listProjectsErr != nil {
		return nil, f.listProjectsErr
	}
	rows := make([]database.ListProjectsRow, 0, len(f.projects))
	for _, project := range f.projects {
		rows = append(rows, database.ListProjectsRow{
			ID:          project.ID,
			Title:       project.Title,
			Description: project.Description,
			CreatedAt:   project.CreatedAt,
			AuthorName:  project.AuthorName,
		})
	}
	return rows, nil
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
