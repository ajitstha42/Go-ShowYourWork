package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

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
	updatedProjects  []database.UpdateProjectParams
	updateProjectErr error
	deletedProjects  []database.DeleteProjectParams
	deleteProjectErr error

	media          map[int64]database.Medium
	mediaSeq       int64
	createdMedia   []database.CreateMediaParams
	createMediaErr error
	listMediaErr   error
	getMediaErr    error
	deletedMedia   []database.DeleteMediaParams
	deleteMediaErr error

	conversations    map[int64]database.Conversation
	conversationSeq  int64
	getConvErr       error
	createConvErr    error
	listConvErr      error
	messages         map[int64][]database.Message
	messageSeq       int64
	createdMessages  []database.CreateMessageParams
	createMessageErr error
	listMessagesErr  error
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

func (f *fakeStore) UpdateProject(_ context.Context, arg database.UpdateProjectParams) (database.Project, error) {
	if f.updateProjectErr != nil {
		return database.Project{}, f.updateProjectErr
	}
	f.updatedProjects = append(f.updatedProjects, arg)
	if project, ok := f.projects[arg.ID]; ok {
		project.Title = arg.Title
		project.Description = arg.Description
		f.projects[arg.ID] = project
	}
	return database.Project{
		ID:          arg.ID,
		UserID:      arg.UserID,
		Title:       arg.Title,
		Description: arg.Description,
	}, nil
}

func (f *fakeStore) DeleteProject(_ context.Context, arg database.DeleteProjectParams) error {
	if f.deleteProjectErr != nil {
		return f.deleteProjectErr
	}
	f.deletedProjects = append(f.deletedProjects, arg)
	delete(f.projects, arg.ID)
	for id, media := range f.media {
		if media.ProjectID == arg.ID {
			delete(f.media, id)
		}
	}
	return nil
}

func (f *fakeStore) ListProjects(_ context.Context, arg database.ListProjectsParams) ([]database.ListProjectsRow, error) {
	if f.listProjectsErr != nil {
		return nil, f.listProjectsErr
	}
	needle := strings.ToLower(strings.TrimSpace(arg.Query))
	rows := make([]database.ListProjectsRow, 0, len(f.projects))
	for _, project := range f.projects {
		if needle != "" {
			haystack := strings.ToLower(project.Title + " " + project.Description + " " + project.AuthorName)
			if !strings.Contains(haystack, needle) {
				continue
			}
		}
		row := database.ListProjectsRow{
			ID:          project.ID,
			Title:       project.Title,
			Description: project.Description,
			CreatedAt:   project.CreatedAt,
			AuthorName:  project.AuthorName,
		}
		var first *database.Medium
		for _, media := range f.media {
			if media.ProjectID != project.ID {
				continue
			}
			if first == nil || media.Position < first.Position ||
				(media.Position == first.Position && media.ID < first.ID) {
				media := media
				first = &media
			}
		}
		if first != nil {
			row.MediaID = first.ID
			row.MediaKind = first.Kind
		}
		rows = append(rows, row)
	}
	sort.Slice(rows, func(i, j int) bool {
		ti, tj := rows[i].CreatedAt.Time, rows[j].CreatedAt.Time
		if !ti.Equal(tj) {
			return ti.After(tj)
		}
		return rows[i].ID > rows[j].ID
	})
	if arg.LimitCount > 0 && int64(len(rows)) > arg.LimitCount {
		rows = rows[:arg.LimitCount]
	}
	return rows, nil
}

func (f *fakeStore) seedMedia(media database.Medium) {
	if f.media == nil {
		f.media = make(map[int64]database.Medium)
	}
	f.media[media.ID] = media
	if media.ID > f.mediaSeq {
		f.mediaSeq = media.ID
	}
}

func (f *fakeStore) CreateMedia(_ context.Context, arg database.CreateMediaParams) (database.Medium, error) {
	if f.createMediaErr != nil {
		return database.Medium{}, f.createMediaErr
	}
	f.mediaSeq++
	f.createdMedia = append(f.createdMedia, arg)
	media := database.Medium{
		ID:          f.mediaSeq,
		ProjectID:   arg.ProjectID,
		Kind:        arg.Kind,
		StorageKey:  arg.StorageKey,
		ContentType: arg.ContentType,
		SizeBytes:   arg.SizeBytes,
	}
	f.seedMedia(media)
	return media, nil
}

func (f *fakeStore) ListMediaByProject(_ context.Context, projectID int64) ([]database.Medium, error) {
	if f.listMediaErr != nil {
		return nil, f.listMediaErr
	}
	var rows []database.Medium
	for _, media := range f.media {
		if media.ProjectID == projectID {
			rows = append(rows, media)
		}
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Position != rows[j].Position {
			return rows[i].Position < rows[j].Position
		}
		return rows[i].ID < rows[j].ID
	})
	return rows, nil
}

func (f *fakeStore) GetMedia(_ context.Context, id int64) (database.Medium, error) {
	if f.getMediaErr != nil {
		return database.Medium{}, f.getMediaErr
	}
	media, ok := f.media[id]
	if !ok {
		return database.Medium{}, pgx.ErrNoRows
	}
	return media, nil
}

func (f *fakeStore) DeleteMedia(_ context.Context, arg database.DeleteMediaParams) error {
	if f.deleteMediaErr != nil {
		return f.deleteMediaErr
	}
	f.deletedMedia = append(f.deletedMedia, arg)
	delete(f.media, arg.ID)
	return nil
}

func (f *fakeStore) seedConversation(conv database.Conversation) {
	if f.conversations == nil {
		f.conversations = make(map[int64]database.Conversation)
	}
	f.conversations[conv.ID] = conv
	if conv.ID > f.conversationSeq {
		f.conversationSeq = conv.ID
	}
}

func (f *fakeStore) seedChatMessage(msg database.Message) {
	if f.messages == nil {
		f.messages = make(map[int64][]database.Message)
	}
	f.messages[msg.ConversationID] = append(f.messages[msg.ConversationID], msg)
	if msg.ID > f.messageSeq {
		f.messageSeq = msg.ID
	}
}

func (f *fakeStore) conversationRow(conv database.Conversation) database.GetConversationRow {
	row := database.GetConversationRow{
		ID:          conv.ID,
		ProjectID:   conv.ProjectID,
		RecruiterID: conv.RecruiterID,
		CreatedAt:   conv.CreatedAt,
	}
	if project, ok := f.projects[conv.ProjectID]; ok {
		row.ProjectTitle = project.Title
		row.OwnerID = project.UserID
		row.OwnerName = project.AuthorName
	}
	if recruiter, ok := f.usersByID[conv.RecruiterID]; ok {
		row.RecruiterName = recruiter.Name
	}
	return row
}

func (f *fakeStore) GetOrCreateConversation(_ context.Context, arg database.GetOrCreateConversationParams) (database.Conversation, error) {
	if f.createConvErr != nil {
		return database.Conversation{}, f.createConvErr
	}
	for _, conv := range f.conversations {
		if conv.ProjectID == arg.ProjectID && conv.RecruiterID == arg.RecruiterID {
			return conv, nil
		}
	}
	f.conversationSeq++
	conv := database.Conversation{
		ID:          f.conversationSeq,
		ProjectID:   arg.ProjectID,
		RecruiterID: arg.RecruiterID,
		CreatedAt:   pgtype.Timestamptz{Time: time.Now(), Valid: true},
	}
	f.seedConversation(conv)
	return conv, nil
}

func (f *fakeStore) GetConversation(_ context.Context, id int64) (database.GetConversationRow, error) {
	if f.getConvErr != nil {
		return database.GetConversationRow{}, f.getConvErr
	}
	conv, ok := f.conversations[id]
	if !ok {
		return database.GetConversationRow{}, pgx.ErrNoRows
	}
	return f.conversationRow(conv), nil
}

func (f *fakeStore) ListConversationsForUser(_ context.Context, userID int64) ([]database.ListConversationsForUserRow, error) {
	if f.listConvErr != nil {
		return nil, f.listConvErr
	}
	var rows []database.ListConversationsForUserRow
	for _, conv := range f.conversations {
		row := f.conversationRow(conv)
		if conv.RecruiterID != userID && row.OwnerID != userID {
			continue
		}
		lastActivity := conv.CreatedAt
		lastMessage := ""
		list := f.messages[conv.ID]
		if len(list) > 0 {
			last := list[len(list)-1]
			lastMessage = last.Body
			lastActivity = last.CreatedAt
		}
		rows = append(rows, database.ListConversationsForUserRow{
			ID:             conv.ID,
			ProjectID:      conv.ProjectID,
			RecruiterID:    conv.RecruiterID,
			ProjectTitle:   row.ProjectTitle,
			OwnerID:        row.OwnerID,
			OwnerName:      row.OwnerName,
			RecruiterName:  row.RecruiterName,
			LastMessage:    lastMessage,
			LastActivityAt: lastActivity,
		})
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].LastActivityAt.Time.Equal(rows[j].LastActivityAt.Time) {
			return rows[i].ID > rows[j].ID
		}
		return rows[i].LastActivityAt.Time.After(rows[j].LastActivityAt.Time)
	})
	return rows, nil
}

func (f *fakeStore) CreateMessage(_ context.Context, arg database.CreateMessageParams) (database.Message, error) {
	if f.createMessageErr != nil {
		return database.Message{}, f.createMessageErr
	}
	f.messageSeq++
	f.createdMessages = append(f.createdMessages, arg)
	msg := database.Message{
		ID:             f.messageSeq,
		ConversationID: arg.ConversationID,
		SenderID:       arg.SenderID,
		Body:           arg.Body,
		CreatedAt:      pgtype.Timestamptz{Time: time.Now(), Valid: true},
	}
	f.seedChatMessage(msg)
	return msg, nil
}

func (f *fakeStore) ListMessages(_ context.Context, conversationID int64) ([]database.ListMessagesRow, error) {
	if f.listMessagesErr != nil {
		return nil, f.listMessagesErr
	}
	var rows []database.ListMessagesRow
	for _, msg := range f.messages[conversationID] {
		row := database.ListMessagesRow{
			ID:             msg.ID,
			ConversationID: msg.ConversationID,
			SenderID:       msg.SenderID,
			Body:           msg.Body,
			CreatedAt:      msg.CreatedAt,
		}
		if sender, ok := f.usersByID[msg.SenderID]; ok {
			row.SenderName = sender.Name
		}
		rows = append(rows, row)
	}
	return rows, nil
}

func testApplication(t *testing.T, store dataStore) *application {
	t.Helper()
	templates, err := newTemplateCache()
	if err != nil {
		t.Fatalf("newTemplateCache: %v", err)
	}
	hub := newChatHub()
	t.Cleanup(hub.Close)
	return &application{queries: store, mail: &fakeMailer{}, hub: hub, templates: templates}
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

func TestLoggerMiddleware(t *testing.T) {
	var buf bytes.Buffer
	old := gin.DefaultWriter
	gin.DefaultWriter = &buf
	defer func() { gin.DefaultWriter = old }()

	router := testRouter(t, &fakeStore{})
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	logged := buf.String()
	if !strings.Contains(logged, "/healthz") || !strings.Contains(logged, "200") {
		t.Errorf("request log missing path/status: %q", logged)
	}
}

func TestRecoveryMiddleware(t *testing.T) {
	router := testRouter(t, &fakeStore{})
	router.GET("/panic", func(c *gin.Context) {
		panic("boom")
	})

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/panic", nil))

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusInternalServerError)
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
