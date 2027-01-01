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
