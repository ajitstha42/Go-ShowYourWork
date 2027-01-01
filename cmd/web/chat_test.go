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

func seedChatUser(t *testing.T, store *fakeStore, id int64, email, name, role string) database.GetUserByEmailRow {
	t.Helper()
	user := testUser(t, id, email, name, role, testPassword)
	store.seedUser(user)
	return user
}

func cookieFor(t *testing.T, store *fakeStore, user database.GetUserByEmailRow) *http.Cookie {
	t.Helper()
	token := seedSession(t, store, user, time.Now().Add(auth.SessionTTL))
	return &http.Cookie{Name: sessionCookieName, Value: token}
}

type chatFixture struct {
	store           *fakeStore
	owner           database.GetUserByEmailRow
	recruiter       database.GetUserByEmailRow
	other           database.GetUserByEmailRow
	ownerCookie     *http.Cookie
	recruiterCookie *http.Cookie
	otherCookie     *http.Cookie
	conv            database.Conversation
}

func seedChat(t *testing.T) *chatFixture {
	t.Helper()
	store := &fakeStore{}
	owner := seedChatUser(t, store, 1, "ada@example.com", "Ada Lovelace", roleRecruitee)
	recruiter := seedChatUser(t, store, 2, "grace@example.com", "Grace Hopper", roleRecruiter)
	other := seedChatUser(t, store, 3, "alan@example.com", "Alan Turing", roleRecruiter)

	store.seedProject(database.GetProjectRow{
		ID:          5,
		UserID:      owner.ID,
		Title:       "Portfolio site",
		Description: "A small site.",
		AuthorName:  owner.Name,
		AuthorEmail: owner.Email,
	})

	conv := database.Conversation{
		ID:          10,
		ProjectID:   5,
		RecruiterID: recruiter.ID,
		CreatedAt:   pgtype.Timestamptz{Time: time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC), Valid: true},
	}
	store.seedConversation(conv)
	store.seedChatMessage(database.Message{
		ID:             100,
		ConversationID: conv.ID,
		SenderID:       recruiter.ID,
		Body:           "Hello Ada",
		CreatedAt:      pgtype.Timestamptz{Time: time.Date(2026, 12, 30, 12, 5, 0, 0, time.UTC), Valid: true},
	})

	return &chatFixture{
		store:           store,
		owner:           owner,
		recruiter:       recruiter,
		other:           other,
		ownerCookie:     cookieFor(t, store, owner),
		recruiterCookie: cookieFor(t, store, recruiter),
		otherCookie:     cookieFor(t, store, other),
		conv:            conv,
	}
}

func TestConversationsInbox(t *testing.T) {
	t.Run("anonymous redirected to login", func(t *testing.T) {
		router := testRouter(t, &fakeStore{})

		rec := getWithCookie(router, "/conversations", nil)

		if rec.Code != http.StatusSeeOther {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusSeeOther)
		}
		if loc := rec.Header().Get("Location"); loc != "/login" {
			t.Errorf("Location = %q, want /login", loc)
		}
	})

	t.Run("recruiter sees conversation with owner name and preview", func(t *testing.T) {
		f := seedChat(t)
		router := testRouter(t, f.store)

		rec := getWithCookie(router, "/conversations", f.recruiterCookie)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
		}
		body := rec.Body.String()
		for _, want := range []string{
			"Portfolio site", "Ada Lovelace", "Hello Ada", `href="/conversations/10"`,
			"Dec 30, 2026",
		} {
			if !strings.Contains(body, want) {
				t.Errorf("inbox missing %q", want)
			}
		}
	})

	t.Run("project owner sees conversation with recruiter name", func(t *testing.T) {
		f := seedChat(t)
		router := testRouter(t, f.store)

		rec := getWithCookie(router, "/conversations", f.ownerCookie)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
		}
		body := rec.Body.String()
		for _, want := range []string{"Portfolio site", "Grace Hopper", "Hello Ada"} {
			if !strings.Contains(body, want) {
				t.Errorf("inbox missing %q", want)
			}
		}
	})

	t.Run("no conversations shows empty state", func(t *testing.T) {
		f := seedChat(t)
		router := testRouter(t, f.store)

		rec := getWithCookie(router, "/conversations", f.otherCookie)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
		}
		if !strings.Contains(rec.Body.String(), "No conversations yet.") {
			t.Error("empty inbox missing empty state")
		}
	})

	t.Run("database error", func(t *testing.T) {
		store := &fakeStore{listConvErr: errors.New("db exploded")}
		user := seedChatUser(t, store, 1, "ada@example.com", "Ada Lovelace", roleRecruitee)
		router := testRouter(t, store)

		rec := getWithCookie(router, "/conversations", cookieFor(t, store, user))

		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusInternalServerError)
		}
		if strings.Contains(rec.Body.String(), "db exploded") {
			t.Error("response leaked internal error")
		}
	})
}

func TestNavShowsMessagesWhenLoggedIn(t *testing.T) {
	f := seedChat(t)
	router := testRouter(t, f.store)

	rec := getWithCookie(router, "/projects", f.recruiterCookie)
	if !strings.Contains(rec.Body.String(), `href="/conversations"`) {
		t.Error("logged-in nav missing Messages link")
	}

	rec = getWithCookie(router, "/projects", nil)
	if strings.Contains(rec.Body.String(), `href="/conversations"`) {
		t.Error("anonymous nav shows Messages link")
	}
}

func TestStartConversation(t *testing.T) {
	t.Run("anonymous redirected to login", func(t *testing.T) {
		router := testRouter(t, &fakeStore{})

		rec := postForm(router, "/projects/5/conversations", url.Values{})

		if rec.Code != http.StatusSeeOther {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusSeeOther)
		}
		if loc := rec.Header().Get("Location"); loc != "/login" {
			t.Errorf("Location = %q, want /login", loc)
		}
	})

	t.Run("recruitee forbidden", func(t *testing.T) {
		f := seedChat(t)
		router := testRouter(t, f.store)

		rec := postFormWithCookie(router, "/projects/5/conversations", url.Values{}, f.ownerCookie)

		if rec.Code != http.StatusForbidden {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusForbidden)
		}
	})

	t.Run("reuses existing conversation", func(t *testing.T) {
		f := seedChat(t)
		router := testRouter(t, f.store)

		rec := postFormWithCookie(router, "/projects/5/conversations", url.Values{}, f.recruiterCookie)

		if rec.Code != http.StatusSeeOther {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusSeeOther)
		}
		if loc := rec.Header().Get("Location"); loc != "/conversations/10" {
			t.Errorf("Location = %q, want /conversations/10", loc)
		}
	})

	t.Run("creates conversation for new project", func(t *testing.T) {
		f := seedChat(t)
		f.store.seedProject(database.GetProjectRow{
			ID: 6, UserID: f.owner.ID, Title: "CLI tool", AuthorName: f.owner.Name, AuthorEmail: f.owner.Email,
		})
		router := testRouter(t, f.store)

		rec := postFormWithCookie(router, "/projects/6/conversations", url.Values{}, f.recruiterCookie)

		if rec.Code != http.StatusSeeOther {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusSeeOther)
		}
		if loc := rec.Header().Get("Location"); loc != "/conversations/11" {
			t.Errorf("Location = %q, want /conversations/11", loc)
		}
		conv, ok := f.store.conversations[11]
		if !ok {
			t.Fatal("conversation 11 not created")
		}
		if conv.ProjectID != 6 || conv.RecruiterID != f.recruiter.ID {
			t.Errorf("created conversation = %+v", conv)
		}
	})

	t.Run("unknown project not found", func(t *testing.T) {
		f := seedChat(t)
		router := testRouter(t, f.store)

		rec := postFormWithCookie(router, "/projects/999/conversations", url.Values{}, f.recruiterCookie)

		if rec.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusNotFound)
		}
	})

	t.Run("database errors", func(t *testing.T) {
		t.Run("project lookup", func(t *testing.T) {
			f := seedChat(t)
			f.store.getProjectErr = errors.New("db exploded")
			router := testRouter(t, f.store)

			rec := postFormWithCookie(router, "/projects/5/conversations", url.Values{}, f.recruiterCookie)

			if rec.Code != http.StatusInternalServerError {
				t.Fatalf("status = %d, want %d", rec.Code, http.StatusInternalServerError)
			}
			if strings.Contains(rec.Body.String(), "db exploded") {
				t.Error("response leaked internal error")
			}
		})

		t.Run("create conversation", func(t *testing.T) {
			f := seedChat(t)
			f.store.createConvErr = errors.New("db exploded")
			router := testRouter(t, f.store)

			rec := postFormWithCookie(router, "/projects/5/conversations", url.Values{}, f.recruiterCookie)

			if rec.Code != http.StatusInternalServerError {
				t.Fatalf("status = %d, want %d", rec.Code, http.StatusInternalServerError)
			}
			if strings.Contains(rec.Body.String(), "db exploded") {
				t.Error("response leaked internal error")
			}
		})
	})
}

func TestViewConversation(t *testing.T) {
	t.Run("participants see messages and send form", func(t *testing.T) {
		for name, cookieFn := range map[string]func(*chatFixture) *http.Cookie{
			"recruiter": func(f *chatFixture) *http.Cookie { return f.recruiterCookie },
			"owner":     func(f *chatFixture) *http.Cookie { return f.ownerCookie },
		} {
			t.Run(name, func(t *testing.T) {
				f := seedChat(t)
				router := testRouter(t, f.store)

				rec := getWithCookie(router, "/conversations/10", cookieFn(f))

				if rec.Code != http.StatusOK {
					t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
				}
				body := rec.Body.String()
				for _, want := range []string{
					"Portfolio site", "Hello Ada", `action="/conversations/10/messages"`,
					`id="messages"`, "Send", `href="/projects/5"`, `src="/static/js/chat.js"`,
				} {
					if !strings.Contains(body, want) {
						t.Errorf("conversation page missing %q", want)
					}
				}
			})
		}
	})

	t.Run("message content is escaped", func(t *testing.T) {
		f := seedChat(t)
		f.store.seedChatMessage(database.Message{
			ID: 101, ConversationID: 10, SenderID: f.recruiter.ID, Body: `<script>alert(1)</script>`,
		})
		router := testRouter(t, f.store)

		rec := getWithCookie(router, "/conversations/10", f.ownerCookie)

		body := rec.Body.String()
		if strings.Contains(body, "<script>alert(1)</script>") {
			t.Error("message body rendered unescaped")
		}
		if !strings.Contains(body, "&lt;script&gt;alert(1)&lt;/script&gt;") {
			t.Error("escaped message body missing")
		}
	})

	t.Run("non-participant forbidden", func(t *testing.T) {
		f := seedChat(t)
		router := testRouter(t, f.store)

		rec := getWithCookie(router, "/conversations/10", f.otherCookie)

		if rec.Code != http.StatusForbidden {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusForbidden)
		}
	})

	t.Run("anonymous redirected to login", func(t *testing.T) {
		router := testRouter(t, &fakeStore{})

		rec := getWithCookie(router, "/conversations/10", nil)

		if rec.Code != http.StatusSeeOther {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusSeeOther)
		}
		if loc := rec.Header().Get("Location"); loc != "/login" {
			t.Errorf("Location = %q, want /login", loc)
		}
	})

	t.Run("unknown or invalid id not found", func(t *testing.T) {
		f := seedChat(t)
		router := testRouter(t, f.store)

		for _, path := range []string{"/conversations/999", "/conversations/abc"} {
			rec := getWithCookie(router, path, f.recruiterCookie)
			if rec.Code != http.StatusNotFound {
				t.Errorf("GET %s status = %d, want %d", path, rec.Code, http.StatusNotFound)
			}
		}
	})

	t.Run("database errors", func(t *testing.T) {
		t.Run("conversation lookup", func(t *testing.T) {
			f := seedChat(t)
			f.store.getConvErr = errors.New("db exploded")
			router := testRouter(t, f.store)

			rec := getWithCookie(router, "/conversations/10", f.recruiterCookie)

			if rec.Code != http.StatusInternalServerError {
				t.Fatalf("status = %d, want %d", rec.Code, http.StatusInternalServerError)
			}
			if strings.Contains(rec.Body.String(), "db exploded") {
				t.Error("response leaked internal error")
			}
		})

		t.Run("messages lookup", func(t *testing.T) {
			f := seedChat(t)
			f.store.listMessagesErr = errors.New("db exploded")
			router := testRouter(t, f.store)

			rec := getWithCookie(router, "/conversations/10", f.recruiterCookie)

			if rec.Code != http.StatusInternalServerError {
				t.Fatalf("status = %d, want %d", rec.Code, http.StatusInternalServerError)
			}
			if strings.Contains(rec.Body.String(), "db exploded") {
				t.Error("response leaked internal error")
			}
		})
	})
}

func TestSendMessage(t *testing.T) {
	t.Run("recruiter sends trimmed message", func(t *testing.T) {
		f := seedChat(t)
		router := testRouter(t, f.store)

		rec := postFormWithCookie(router, "/conversations/10/messages", url.Values{
			"body": {"  Hello there  "},
		}, f.recruiterCookie)

		if rec.Code != http.StatusSeeOther {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusSeeOther)
		}
		if loc := rec.Header().Get("Location"); loc != "/conversations/10" {
			t.Errorf("Location = %q, want /conversations/10", loc)
		}
		if len(f.store.createdMessages) != 1 {
			t.Fatalf("CreateMessage calls = %d, want 1", len(f.store.createdMessages))
		}
		arg := f.store.createdMessages[0]
		if arg.ConversationID != 10 || arg.SenderID != f.recruiter.ID || arg.Body != "Hello there" {
			t.Errorf("CreateMessage arg = %+v", arg)
		}
	})

	t.Run("owner replies", func(t *testing.T) {
		f := seedChat(t)
		router := testRouter(t, f.store)

		rec := postFormWithCookie(router, "/conversations/10/messages", url.Values{
			"body": {"Hi Grace"},
		}, f.ownerCookie)

		if rec.Code != http.StatusSeeOther {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusSeeOther)
		}
		if len(f.store.createdMessages) != 1 || f.store.createdMessages[0].SenderID != f.owner.ID {
			t.Errorf("created messages = %+v", f.store.createdMessages)
		}
	})

	t.Run("validation errors", func(t *testing.T) {
		tests := []struct {
			name      string
			body      string
			wantError string
		}{
			{"empty", "   ", "Message is required."},
			{"too long", strings.Repeat("a", maxChatMessageLen+1), "Message must be 4000 characters or fewer."},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				f := seedChat(t)
				router := testRouter(t, f.store)

				rec := postFormWithCookie(router, "/conversations/10/messages", url.Values{
					"body": {tt.body},
				}, f.recruiterCookie)

				if rec.Code != http.StatusUnprocessableEntity {
					t.Fatalf("status = %d, want %d", rec.Code, http.StatusUnprocessableEntity)
				}
				body := rec.Body.String()
				if !strings.Contains(body, tt.wantError) {
					t.Errorf("response missing %q", tt.wantError)
				}
				if !strings.Contains(body, "Hello Ada") {
					t.Error("validation response lost existing messages")
				}
				if len(f.store.createdMessages) != 0 {
					t.Errorf("CreateMessage calls = %d, want 0", len(f.store.createdMessages))
				}
			})
		}
	})

	t.Run("non-participant forbidden", func(t *testing.T) {
		f := seedChat(t)
		router := testRouter(t, f.store)

		rec := postFormWithCookie(router, "/conversations/10/messages", url.Values{
			"body": {"Sneaky"},
		}, f.otherCookie)

		if rec.Code != http.StatusForbidden {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusForbidden)
		}
		if len(f.store.createdMessages) != 0 {
			t.Errorf("CreateMessage calls = %d, want 0", len(f.store.createdMessages))
		}
	})

	t.Run("anonymous redirected to login", func(t *testing.T) {
		router := testRouter(t, &fakeStore{})

		rec := postForm(router, "/conversations/10/messages", url.Values{"body": {"Hi"}})

		if rec.Code != http.StatusSeeOther {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusSeeOther)
		}
		if loc := rec.Header().Get("Location"); loc != "/login" {
			t.Errorf("Location = %q, want /login", loc)
		}
	})

	t.Run("database error", func(t *testing.T) {
		f := seedChat(t)
		f.store.createMessageErr = errors.New("db exploded")
		router := testRouter(t, f.store)

		rec := postFormWithCookie(router, "/conversations/10/messages", url.Values{
			"body": {"Hello"},
		}, f.recruiterCookie)

		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusInternalServerError)
		}
		if strings.Contains(rec.Body.String(), "db exploded") {
			t.Error("response leaked internal error")
		}
	})
}

func TestConversationMessagesPartial(t *testing.T) {
	t.Run("participant gets only messages partial", func(t *testing.T) {
		f := seedChat(t)
		router := testRouter(t, f.store)

		rec := getWithCookie(router, "/conversations/10/messages", f.ownerCookie)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
		}
		body := rec.Body.String()
		if !strings.Contains(body, `id="messages"`) || !strings.Contains(body, "Hello Ada") {
			t.Error("partial missing messages content")
		}
		if strings.Contains(body, "<html") {
			t.Error("partial rendered the full page layout")
		}
	})

	t.Run("non-participant forbidden", func(t *testing.T) {
		f := seedChat(t)
		router := testRouter(t, f.store)

		rec := getWithCookie(router, "/conversations/10/messages", f.otherCookie)

		if rec.Code != http.StatusForbidden {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusForbidden)
		}
	})
}

func TestProjectPageMessageButton(t *testing.T) {
	f := seedChat(t)
	router := testRouter(t, f.store)

	rec := getWithCookie(router, "/projects/5", f.recruiterCookie)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `action="/projects/5/conversations"`) {
		t.Error("recruiter project page missing message form")
	}
	if !strings.Contains(body, "Message recruitee") {
		t.Error("recruiter project page missing message button")
	}

	for name, cookie := range map[string]*http.Cookie{"anonymous": nil, "recruitee": f.ownerCookie} {
		body := getWithCookie(router, "/projects/5", cookie).Body.String()
		if strings.Contains(body, `action="/projects/5/conversations"`) {
			t.Errorf("%s project page shows message form", name)
		}
	}
}
