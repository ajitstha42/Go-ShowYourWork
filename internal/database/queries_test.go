package database

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func createTestUser(t *testing.T, q *Queries, email, name, role string) CreateUserRow {
	t.Helper()
	user, err := q.CreateUser(context.Background(), CreateUserParams{
		Email:        email,
		PasswordHash: "hash-" + email,
		Name:         name,
		Role:         role,
	})
	if err != nil {
		t.Fatalf("CreateUser(%q): %v", email, err)
	}
	return user
}

func createTestProject(t *testing.T, q *Queries, userID int64, title, description string) Project {
	t.Helper()
	project, err := q.CreateProject(context.Background(), CreateProjectParams{
		UserID:      userID,
		Title:       title,
		Description: description,
	})
	if err != nil {
		t.Fatalf("CreateProject(%q): %v", title, err)
	}
	return project
}

func TestPing(t *testing.T) {
	db := newTestDB(t)

	got, err := db.Ping(context.Background())
	if err != nil {
		t.Fatalf("Ping: %v", err)
	}
	if got != 1 {
		t.Errorf("Ping = %d, want 1", got)
	}
}

func TestCreateUserAndGetByEmail(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()

	created, err := db.CreateUser(ctx, CreateUserParams{
		Email:        "Ada@Example.com",
		PasswordHash: "secret-hash",
		Name:         "Ada Lovelace",
		Role:         "recruitee",
	})
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	if created.ID == 0 {
		t.Error("CreateUser returned zero ID")
	}
	if created.Email != "Ada@Example.com" || created.Name != "Ada Lovelace" || created.Role != "recruitee" {
		t.Errorf("CreateUser returned %+v", created)
	}

	// email is citext, so lookups are case-insensitive.
	got, err := db.GetUserByEmail(ctx, "ada@example.com")
	if err != nil {
		t.Fatalf("GetUserByEmail: %v", err)
	}
	if got.ID != created.ID || got.Email != created.Email || got.Name != created.Name || got.Role != created.Role {
		t.Errorf("GetUserByEmail = %+v, want %+v", got, created)
	}
	if got.PasswordHash != "secret-hash" {
		t.Errorf("PasswordHash = %q, want secret-hash", got.PasswordHash)
	}
}

func TestGetUserByEmailNotFound(t *testing.T) {
	db := newTestDB(t)

	_, err := db.GetUserByEmail(context.Background(), "nobody@example.com")
	if !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("err = %v, want pgx.ErrNoRows", err)
	}
}

func TestCreateUserDuplicateEmail(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	createTestUser(t, db.Queries, "ada@example.com", "Ada Lovelace", "recruitee")

	_, err := db.CreateUser(ctx, CreateUserParams{
		Email:        "ADA@example.com",
		PasswordHash: "another-hash",
		Name:         "Ada Again",
		Role:         "recruiter",
	})
	if err == nil {
		t.Fatal("CreateUser with duplicate email succeeded, want unique violation")
	}
}

func TestSessionLifecycle(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	user := createTestUser(t, db.Queries, "ada@example.com", "Ada Lovelace", "recruitee")

	validHash := []byte("valid-token-hash")
	if err := db.CreateSession(ctx, CreateSessionParams{
		TokenHash: validHash,
		UserID:    user.ID,
		ExpiresAt: pgtype.Timestamptz{Time: time.Now().Add(time.Hour), Valid: true},
	}); err != nil {
		t.Fatalf("CreateSession: %v", err)
	}

	got, err := db.GetSessionUser(ctx, validHash)
	if err != nil {
		t.Fatalf("GetSessionUser: %v", err)
	}
	if got.ID != user.ID || got.Email != user.Email || got.Name != user.Name || got.Role != user.Role {
		t.Errorf("GetSessionUser = %+v, want user %+v", got, user)
	}

	expiredHash := []byte("expired-token-hash")
	if err := db.CreateSession(ctx, CreateSessionParams{
		TokenHash: expiredHash,
		UserID:    user.ID,
		ExpiresAt: pgtype.Timestamptz{Time: time.Now().Add(-time.Hour), Valid: true},
	}); err != nil {
		t.Fatalf("CreateSession(expired): %v", err)
	}

	if _, err := db.GetSessionUser(ctx, expiredHash); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("expired session err = %v, want pgx.ErrNoRows", err)
	}
	if _, err := db.GetSessionUser(ctx, []byte("unknown")); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("unknown session err = %v, want pgx.ErrNoRows", err)
	}

	if err := db.DeleteExpiredSessions(ctx); err != nil {
		t.Fatalf("DeleteExpiredSessions: %v", err)
	}
	if _, err := db.GetSessionUser(ctx, validHash); err != nil {
		t.Errorf("valid session removed by DeleteExpiredSessions: %v", err)
	}

	if err := db.DeleteSession(ctx, validHash); err != nil {
		t.Fatalf("DeleteSession: %v", err)
	}
	if _, err := db.GetSessionUser(ctx, validHash); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("deleted session err = %v, want pgx.ErrNoRows", err)
	}
}

func TestProjectLifecycle(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	owner := createTestUser(t, db.Queries, "ada@example.com", "Ada Lovelace", "recruitee")
	other := createTestUser(t, db.Queries, "grace@example.com", "Grace Hopper", "recruitee")

	created, err := db.CreateProject(ctx, CreateProjectParams{
		UserID:      owner.ID,
		Title:       "Portfolio site",
		Description: "Built with Go.",
	})
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	if created.ID == 0 || created.UserID != owner.ID || created.Title != "Portfolio site" || created.Description != "Built with Go." {
		t.Errorf("CreateProject = %+v", created)
	}

	got, err := db.GetProject(ctx, created.ID)
	if err != nil {
		t.Fatalf("GetProject: %v", err)
	}
	if got.UserID != owner.ID || got.Title != "Portfolio site" || got.Description != "Built with Go." {
		t.Errorf("GetProject = %+v", got)
	}
	if got.AuthorName != "Ada Lovelace" || got.AuthorEmail != "ada@example.com" {
		t.Errorf("GetProject author = (%q, %q), want (Ada Lovelace, ada@example.com)", got.AuthorName, got.AuthorEmail)
	}

	// Update is scoped to the owner: another user changes nothing.
	if _, err := db.UpdateProject(ctx, UpdateProjectParams{
		ID:          created.ID,
		Title:       "Hijacked",
		Description: "Nope",
		UserID:      other.ID,
	}); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("non-owner UpdateProject err = %v, want pgx.ErrNoRows", err)
	}

	updated, err := db.UpdateProject(ctx, UpdateProjectParams{
		ID:          created.ID,
		Title:       "Updated title",
		Description: "Updated description",
		UserID:      owner.ID,
	})
	if err != nil {
		t.Fatalf("UpdateProject: %v", err)
	}
	if updated.Title != "Updated title" || updated.Description != "Updated description" {
		t.Errorf("UpdateProject = %+v", updated)
	}

	// Delete is scoped to the owner too.
	if err := db.DeleteProject(ctx, DeleteProjectParams{ID: created.ID, UserID: other.ID}); err != nil {
		t.Fatalf("non-owner DeleteProject returned an error: %v", err)
	}
	if _, err := db.GetProject(ctx, created.ID); err != nil {
		t.Fatalf("project deleted by non-owner: %v", err)
	}

	if err := db.DeleteProject(ctx, DeleteProjectParams{ID: created.ID, UserID: owner.ID}); err != nil {
		t.Fatalf("DeleteProject: %v", err)
	}
	if _, err := db.GetProject(ctx, created.ID); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("deleted project err = %v, want pgx.ErrNoRows", err)
	}
}

func TestGetProjectNotFound(t *testing.T) {
	db := newTestDB(t)

	_, err := db.GetProject(context.Background(), 999)
	if !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("err = %v, want pgx.ErrNoRows", err)
	}
}

func TestListProjectsOrderAndLimit(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	owner := createTestUser(t, db.Queries, "ada@example.com", "Ada Lovelace", "recruitee")

	base := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	older := createTestProject(t, db.Queries, owner.ID, "Older", "")
	newer := createTestProject(t, db.Queries, owner.ID, "Newer", "")
	tie := createTestProject(t, db.Queries, owner.ID, "Tie", "")

	for id, ts := range map[int64]time.Time{
		older.ID: base,
		newer.ID: base.Add(time.Hour),
		tie.ID:   base.Add(time.Hour),
	} {
		if _, err := db.conn.Exec(ctx, "UPDATE projects SET created_at = $1 WHERE id = $2", ts, id); err != nil {
			t.Fatalf("set created_at for %d: %v", id, err)
		}
	}

	rows, err := db.ListProjects(ctx, ListProjectsParams{Query: "", LimitCount: 10})
	if err != nil {
		t.Fatalf("ListProjects: %v", err)
	}
	wantOrder := []int64{tie.ID, newer.ID, older.ID} // created_at DESC, id DESC
	if len(rows) != len(wantOrder) {
		t.Fatalf("got %d rows, want %d", len(rows), len(wantOrder))
	}
	for i, wantID := range wantOrder {
		if rows[i].ID != wantID {
			t.Errorf("rows[%d].ID = %d, want %d", i, rows[i].ID, wantID)
		}
	}

	limited, err := db.ListProjects(ctx, ListProjectsParams{Query: "", LimitCount: 2})
	if err != nil {
		t.Fatalf("ListProjects(limit): %v", err)
	}
	if len(limited) != 2 || limited[0].ID != tie.ID || limited[1].ID != newer.ID {
		t.Errorf("limited rows = %+v, want first two new/newer", limited)
	}
}

func TestListProjectsSearch(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	ada := createTestUser(t, db.Queries, "ada@example.com", "Ada Lovelace", "recruitee")
	linus := createTestUser(t, db.Queries, "linus@example.com", "Linus Torvalds", "recruitee")

	portfolio := createTestProject(t, db.Queries, ada.ID, "Portfolio site", "A small site built with Go and htmx.")
	cli := createTestProject(t, db.Queries, linus.ID, "CLI tool", "Written in Go.")

	tests := []struct {
		name  string
		query string
		want  []int64
	}{
		{"empty returns all", "", []int64{cli.ID, portfolio.ID}},
		{"matches title case-insensitively", "PORTFOLIO", []int64{portfolio.ID}},
		{"matches description", "htmx", []int64{portfolio.ID}},
		{"matches author", "linus", []int64{cli.ID}},
		{"no match", "zzz", nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rows, err := db.ListProjects(ctx, ListProjectsParams{Query: tt.query, LimitCount: 10})
			if err != nil {
				t.Fatalf("ListProjects(%q): %v", tt.query, err)
			}
			if len(rows) != len(tt.want) {
				t.Fatalf("got %d rows, want %d", len(rows), len(tt.want))
			}
			for i, wantID := range tt.want {
				if rows[i].ID != wantID {
					t.Errorf("rows[%d].ID = %d, want %d", i, rows[i].ID, wantID)
				}
			}
		})
	}
}

func TestListProjectsFirstMedia(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	owner := createTestUser(t, db.Queries, "ada@example.com", "Ada Lovelace", "recruitee")

	withMedia := createTestProject(t, db.Queries, owner.ID, "With media", "")
	withoutMedia := createTestProject(t, db.Queries, owner.ID, "Without media", "")

	first := createTestMedia(t, db.Queries, withMedia.ID, "image", "projects/1/a.png")
	second := createTestMedia(t, db.Queries, withMedia.ID, "video", "projects/1/b.mp4")
	// Make the second media row have the lower position so the query's
	// position ordering is what picks it.
	if _, err := db.conn.Exec(ctx, "UPDATE media SET position = 5 WHERE id = $1", first.ID); err != nil {
		t.Fatalf("update position: %v", err)
	}
	if _, err := db.conn.Exec(ctx, "UPDATE media SET position = 0 WHERE id = $1", second.ID); err != nil {
		t.Fatalf("update position: %v", err)
	}

	rows, err := db.ListProjects(ctx, ListProjectsParams{Query: "", LimitCount: 10})
	if err != nil {
		t.Fatalf("ListProjects: %v", err)
	}
	byID := make(map[int64]ListProjectsRow, len(rows))
	for _, row := range rows {
		byID[row.ID] = row
	}

	gotMedia := byID[withMedia.ID]
	if gotMedia.MediaID != second.ID || gotMedia.MediaKind != "video" {
		t.Errorf("first media = (%d, %q), want (%d, %q)", gotMedia.MediaID, gotMedia.MediaKind, second.ID, "video")
	}
	gotNone := byID[withoutMedia.ID]
	if gotNone.MediaID != 0 || gotNone.MediaKind != "" {
		t.Errorf("no-media project = (%d, %q), want (0, \"\")", gotNone.MediaID, gotNone.MediaKind)
	}
}

func createTestMedia(t *testing.T, q *Queries, projectID int64, kind, storageKey string) Medium {
	t.Helper()
	media, err := q.CreateMedia(context.Background(), CreateMediaParams{
		ProjectID:   projectID,
		Kind:        kind,
		StorageKey:  storageKey,
		ContentType: "image/png",
		SizeBytes:   1234,
	})
	if err != nil {
		t.Fatalf("CreateMedia(%q): %v", storageKey, err)
	}
	return media
}

func TestMediaLifecycle(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	owner := createTestUser(t, db.Queries, "ada@example.com", "Ada Lovelace", "recruitee")
	project := createTestProject(t, db.Queries, owner.ID, "Portfolio site", "")

	first := createTestMedia(t, db.Queries, project.ID, "image", "projects/1/a.png")
	second := createTestMedia(t, db.Queries, project.ID, "image", "projects/1/b.png")
	if first.Position != 0 || second.Position != 1 {
		t.Errorf("positions = (%d, %d), want (0, 1)", first.Position, second.Position)
	}
	if first.ProjectID != project.ID || first.Kind != "image" || first.ContentType != "image/png" || first.SizeBytes != 1234 {
		t.Errorf("CreateMedia = %+v", first)
	}

	// storage_key is unique.
	if _, err := db.CreateMedia(ctx, CreateMediaParams{
		ProjectID:   project.ID,
		Kind:        "image",
		StorageKey:  "projects/1/a.png",
		ContentType: "image/png",
		SizeBytes:   1,
	}); err == nil {
		t.Error("CreateMedia with duplicate storage key succeeded, want unique violation")
	}

	// ListMediaByProject orders by position, then id.
	if _, err := db.conn.Exec(ctx, "UPDATE media SET position = 2 WHERE id = $1", first.ID); err != nil {
		t.Fatalf("update position: %v", err)
	}
	if _, err := db.conn.Exec(ctx, "UPDATE media SET position = 0 WHERE id = $1", second.ID); err != nil {
		t.Fatalf("update position: %v", err)
	}
	list, err := db.ListMediaByProject(ctx, project.ID)
	if err != nil {
		t.Fatalf("ListMediaByProject: %v", err)
	}
	if len(list) != 2 || list[0].ID != second.ID || list[1].ID != first.ID {
		t.Errorf("ListMediaByProject order wrong: %+v", list)
	}

	got, err := db.GetMedia(ctx, first.ID)
	if err != nil {
		t.Fatalf("GetMedia: %v", err)
	}
	if got.ID != first.ID || got.StorageKey != "projects/1/a.png" {
		t.Errorf("GetMedia = %+v", got)
	}
	if _, err := db.GetMedia(ctx, 999); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("missing GetMedia err = %v, want pgx.ErrNoRows", err)
	}

	// DeleteMedia is scoped to the project.
	otherProject := createTestProject(t, db.Queries, owner.ID, "Other", "")
	if err := db.DeleteMedia(ctx, DeleteMediaParams{ID: first.ID, ProjectID: otherProject.ID}); err != nil {
		t.Fatalf("DeleteMedia(scoped): %v", err)
	}
	if _, err := db.GetMedia(ctx, first.ID); err != nil {
		t.Fatalf("media deleted by wrong project: %v", err)
	}

	if err := db.DeleteMedia(ctx, DeleteMediaParams{ID: first.ID, ProjectID: project.ID}); err != nil {
		t.Fatalf("DeleteMedia: %v", err)
	}
	if _, err := db.GetMedia(ctx, first.ID); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("deleted media err = %v, want pgx.ErrNoRows", err)
	}
}

func TestDeletingProjectCascadesMedia(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	owner := createTestUser(t, db.Queries, "ada@example.com", "Ada Lovelace", "recruitee")
	project := createTestProject(t, db.Queries, owner.ID, "Portfolio site", "")
	media := createTestMedia(t, db.Queries, project.ID, "image", "projects/1/a.png")

	if err := db.DeleteProject(ctx, DeleteProjectParams{ID: project.ID, UserID: owner.ID}); err != nil {
		t.Fatalf("DeleteProject: %v", err)
	}
	if _, err := db.GetMedia(ctx, media.ID); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("media row left after project delete: err = %v", err)
	}
}

func createTestConversation(t *testing.T, q *Queries, projectID, recruiterID int64) Conversation {
	t.Helper()
	conv, err := q.GetOrCreateConversation(context.Background(), GetOrCreateConversationParams{
		ProjectID:   projectID,
		RecruiterID: recruiterID,
	})
	if err != nil {
		t.Fatalf("GetOrCreateConversation(project=%d, recruiter=%d): %v", projectID, recruiterID, err)
	}
	return conv
}

func createTestMessage(t *testing.T, q *Queries, conversationID, senderID int64, body string) Message {
	t.Helper()
	msg, err := q.CreateMessage(context.Background(), CreateMessageParams{
		ConversationID: conversationID,
		SenderID:       senderID,
		Body:           body,
	})
	if err != nil {
		t.Fatalf("CreateMessage(%q): %v", body, err)
	}
	return msg
}

func TestConversationLifecycle(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	owner := createTestUser(t, db.Queries, "ada@example.com", "Ada Lovelace", "recruitee")
	otherOwner := createTestUser(t, db.Queries, "linus@example.com", "Linus Torvalds", "recruitee")
	recruiter := createTestUser(t, db.Queries, "grace@example.com", "Grace Hopper", "recruiter")
	otherRecruiter := createTestUser(t, db.Queries, "alan@example.com", "Alan Turing", "recruiter")

	project := createTestProject(t, db.Queries, owner.ID, "Portfolio site", "")
	otherProject := createTestProject(t, db.Queries, otherOwner.ID, "CLI tool", "")

	created := createTestConversation(t, db.Queries, project.ID, recruiter.ID)
	if created.ID == 0 || created.ProjectID != project.ID || created.RecruiterID != recruiter.ID {
		t.Errorf("GetOrCreateConversation = %+v", created)
	}

	// Calling again for the same (project, recruiter) returns the same row.
	again := createTestConversation(t, db.Queries, project.ID, recruiter.ID)
	if again.ID != created.ID {
		t.Errorf("second GetOrCreateConversation ID = %d, want %d", again.ID, created.ID)
	}

	// Different recruiter on the same project is a separate conversation.
	otherConv := createTestConversation(t, db.Queries, project.ID, otherRecruiter.ID)
	if otherConv.ID == created.ID {
		t.Error("different recruiter reused conversation ID")
	}

	// Same recruiter on a different project is a separate conversation too.
	otherProjectConv := createTestConversation(t, db.Queries, otherProject.ID, recruiter.ID)
	if otherProjectConv.ID == created.ID {
		t.Error("different project reused conversation ID")
	}

	got, err := db.GetConversation(ctx, created.ID)
	if err != nil {
		t.Fatalf("GetConversation: %v", err)
	}
	if got.ProjectID != project.ID || got.RecruiterID != recruiter.ID {
		t.Errorf("GetConversation ids = (project %d, recruiter %d), want (%d, %d)", got.ProjectID, got.RecruiterID, project.ID, recruiter.ID)
	}
	if got.ProjectTitle != "Portfolio site" {
		t.Errorf("ProjectTitle = %q, want Portfolio site", got.ProjectTitle)
	}
	if got.OwnerID != owner.ID || got.OwnerName != "Ada Lovelace" {
		t.Errorf("owner = (%d, %q), want (%d, Ada Lovelace)", got.OwnerID, got.OwnerName, owner.ID)
	}
	if got.RecruiterName != "Grace Hopper" {
		t.Errorf("RecruiterName = %q, want Grace Hopper", got.RecruiterName)
	}

	if _, err := db.GetConversation(ctx, 9999); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("missing GetConversation err = %v, want pgx.ErrNoRows", err)
	}
}

func TestListConversationsForUser(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	owner := createTestUser(t, db.Queries, "ada@example.com", "Ada Lovelace", "recruitee")
	otherOwner := createTestUser(t, db.Queries, "linus@example.com", "Linus Torvalds", "recruitee")
	recruiter := createTestUser(t, db.Queries, "grace@example.com", "Grace Hopper", "recruiter")
	otherRecruiter := createTestUser(t, db.Queries, "alan@example.com", "Alan Turing", "recruiter")

	project := createTestProject(t, db.Queries, owner.ID, "Portfolio site", "")
	otherProject := createTestProject(t, db.Queries, owner.ID, "CLI tool", "")
	foreignProject := createTestProject(t, db.Queries, otherOwner.ID, "Design system", "")

	base := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	conv1 := createTestConversation(t, db.Queries, project.ID, recruiter.ID)
	conv2 := createTestConversation(t, db.Queries, otherProject.ID, recruiter.ID)
	conv3 := createTestConversation(t, db.Queries, foreignProject.ID, recruiter.ID)
	conv4 := createTestConversation(t, db.Queries, project.ID, otherRecruiter.ID)

	setConversationTime := func(id int64, ts time.Time) {
		t.Helper()
		if _, err := db.conn.Exec(ctx, "UPDATE conversations SET created_at = $1 WHERE id = $2", ts, id); err != nil {
			t.Fatalf("set conversation time: %v", err)
		}
	}
	setMessageTime := func(id int64, ts time.Time) {
		t.Helper()
		if _, err := db.conn.Exec(ctx, "UPDATE messages SET created_at = $1 WHERE id = $2", ts, id); err != nil {
			t.Fatalf("set message time: %v", err)
		}
	}

	setConversationTime(conv1.ID, base)
	conv1Old := createTestMessage(t, db.Queries, conv1.ID, recruiter.ID, "older message")
	setMessageTime(conv1Old.ID, base.Add(2*time.Hour))
	conv1Latest := createTestMessage(t, db.Queries, conv1.ID, owner.ID, "latest in conv1")
	setMessageTime(conv1Latest.ID, base.Add(4*time.Hour))

	setConversationTime(conv2.ID, base.Add(time.Hour)) // no messages: falls back to created_at

	setConversationTime(conv3.ID, base)
	conv3Msg := createTestMessage(t, db.Queries, conv3.ID, recruiter.ID, "conv3 message")
	setMessageTime(conv3Msg.ID, base.Add(3*time.Hour))

	setConversationTime(conv4.ID, base.Add(5*time.Hour))
	conv4Msg := createTestMessage(t, db.Queries, conv4.ID, otherRecruiter.ID, "conv4 message")
	setMessageTime(conv4Msg.ID, base.Add(5*time.Hour))

	t.Run("recruiter sees own conversations ordered by activity", func(t *testing.T) {
		rows, err := db.ListConversationsForUser(ctx, recruiter.ID)
		if err != nil {
			t.Fatalf("ListConversationsForUser: %v", err)
		}
		wantIDs := []int64{conv1.ID, conv3.ID, conv2.ID}
		if len(rows) != len(wantIDs) {
			t.Fatalf("got %d conversations, want %d: %+v", len(rows), len(wantIDs), rows)
		}
		for i, wantID := range wantIDs {
			if rows[i].ID != wantID {
				t.Errorf("rows[%d].ID = %d, want %d", i, rows[i].ID, wantID)
			}
		}
		if rows[0].LastMessage != "latest in conv1" {
			t.Errorf("conv1 last message = %q, want latest in conv1", rows[0].LastMessage)
		}
		if rows[0].ProjectTitle != "Portfolio site" || rows[0].OwnerName != "Ada Lovelace" || rows[0].RecruiterName != "Grace Hopper" {
			t.Errorf("conv1 details = %+v", rows[0])
		}
		if rows[1].LastMessage != "conv3 message" || rows[1].OwnerName != "Linus Torvalds" {
			t.Errorf("conv3 details = %+v", rows[1])
		}
		if rows[2].LastMessage != "" {
			t.Errorf("conv2 last message = %q, want empty", rows[2].LastMessage)
		}
	})

	t.Run("project owner sees conversations on own projects", func(t *testing.T) {
		rows, err := db.ListConversationsForUser(ctx, owner.ID)
		if err != nil {
			t.Fatalf("ListConversationsForUser: %v", err)
		}
		wantIDs := []int64{conv4.ID, conv1.ID, conv2.ID}
		if len(rows) != len(wantIDs) {
			t.Fatalf("got %d conversations, want %d", len(rows), len(wantIDs))
		}
		for i, wantID := range wantIDs {
			if rows[i].ID != wantID {
				t.Errorf("rows[%d].ID = %d, want %d", i, rows[i].ID, wantID)
			}
		}
	})

	t.Run("other recruiter sees only their conversation", func(t *testing.T) {
		rows, err := db.ListConversationsForUser(ctx, otherRecruiter.ID)
		if err != nil {
			t.Fatalf("ListConversationsForUser: %v", err)
		}
		if len(rows) != 1 || rows[0].ID != conv4.ID {
			t.Errorf("rows = %+v, want only conversation %d", rows, conv4.ID)
		}
	})
}

func TestMessages(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	owner := createTestUser(t, db.Queries, "ada@example.com", "Ada Lovelace", "recruitee")
	recruiter := createTestUser(t, db.Queries, "grace@example.com", "Grace Hopper", "recruiter")
	project := createTestProject(t, db.Queries, owner.ID, "Portfolio site", "")
	conv := createTestConversation(t, db.Queries, project.ID, recruiter.ID)

	first := createTestMessage(t, db.Queries, conv.ID, recruiter.ID, "Hello there")
	if first.ID == 0 || first.ConversationID != conv.ID || first.SenderID != recruiter.ID || first.Body != "Hello there" {
		t.Errorf("CreateMessage = %+v", first)
	}
	second := createTestMessage(t, db.Queries, conv.ID, owner.ID, "Hi back")

	list, err := db.ListMessages(ctx, conv.ID)
	if err != nil {
		t.Fatalf("ListMessages: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("got %d messages, want 2", len(list))
	}
	if list[0].ID != first.ID || list[0].Body != "Hello there" || list[0].SenderName != "Grace Hopper" {
		t.Errorf("list[0] = %+v", list[0])
	}
	if list[1].ID != second.ID || list[1].Body != "Hi back" || list[1].SenderName != "Ada Lovelace" {
		t.Errorf("list[1] = %+v", list[1])
	}

	empty, err := db.ListMessages(ctx, 9999)
	if err != nil {
		t.Fatalf("ListMessages(empty): %v", err)
	}
	if len(empty) != 0 {
		t.Errorf("messages for unknown conversation = %d, want 0", len(empty))
	}

	// Deleting the project cascades to its conversations and messages.
	if err := db.DeleteProject(ctx, DeleteProjectParams{ID: project.ID, UserID: owner.ID}); err != nil {
		t.Fatalf("DeleteProject: %v", err)
	}
	if _, err := db.GetConversation(ctx, conv.ID); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("conversation left after project delete: err = %v", err)
	}
	left, err := db.ListMessages(ctx, conv.ID)
	if err != nil {
		t.Fatalf("ListMessages after delete: %v", err)
	}
	if len(left) != 0 {
		t.Errorf("messages left after project delete: %d", len(left))
	}
}
