package main

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/ajitstha42/go-showyourwork/internal/database"
	"github.com/ajitstha42/go-showyourwork/internal/mailer"
)

type fakeMailer struct {
	sent []mailer.Message
	err  error
}

func (f *fakeMailer) Send(_ context.Context, msg mailer.Message) error {
	if f.err != nil {
		return f.err
	}
	f.sent = append(f.sent, msg)
	return nil
}

func testRouterWithMail(t *testing.T, store dataStore, mail emailSender) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	app := testApplication(t, store)
	app.mail = mail
	return app.routes()
}

func seedContactProject(store *fakeStore) {
	store.seedProject(database.GetProjectRow{
		ID:          5,
		UserID:      1,
		Title:       "Portfolio site",
		Description: "A small site.",
		AuthorName:  "Ada Lovelace",
		AuthorEmail: "ada@example.com",
	})
}

func validContactValues() url.Values {
	return url.Values{
		"subject": {"Hello Ada"},
		"message": {"We loved your work."},
	}
}

func TestContactFormAccess(t *testing.T) {
	t.Run("anonymous redirected to login", func(t *testing.T) {
		store := &fakeStore{}
		seedContactProject(store)
		router := testRouter(t, store)

		rec := getWithCookie(router, "/projects/5/contact", nil)

		if rec.Code != http.StatusSeeOther {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusSeeOther)
		}
		if loc := rec.Header().Get("Location"); loc != "/login" {
			t.Errorf("Location = %q, want /login", loc)
		}
	})

	t.Run("recruitee forbidden", func(t *testing.T) {
		store := &fakeStore{}
		seedContactProject(store)
		router := testRouter(t, store)

		rec := getWithCookie(router, "/projects/5/contact", recruiteeSession(t, store, 1))

		if rec.Code != http.StatusForbidden {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusForbidden)
		}
	})

	t.Run("recruiter sees prefilled form", func(t *testing.T) {
		store := &fakeStore{}
		seedContactProject(store)
		router := testRouter(t, store)

		rec := getWithCookie(router, "/projects/5/contact", recruiterSession(t, store))

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
		}
		body := rec.Body.String()
		for _, want := range []string{
			"Contact Ada Lovelace",
			`action="/projects/5/contact"`,
			`name="subject"`,
			`value="About Portfolio site"`,
			`name="message"`,
		} {
			if !strings.Contains(body, want) {
				t.Errorf("contact form missing %q", want)
			}
		}
	})

	t.Run("missing project 404", func(t *testing.T) {
		store := &fakeStore{}
		router := testRouter(t, store)

		for _, path := range []string{"/projects/999/contact", "/projects/not-a-number/contact"} {
			rec := getWithCookie(router, path, recruiterSession(t, store))
			if rec.Code != http.StatusNotFound {
				t.Errorf("GET %s status = %d, want %d", path, rec.Code, http.StatusNotFound)
			}
		}
	})
}

func TestContactPostSendsEmail(t *testing.T) {
	store := &fakeStore{}
	seedContactProject(store)
	mail := &fakeMailer{}
	router := testRouterWithMail(t, store, mail)
	cookie := recruiterSession(t, store)

	rec := postFormWithCookie(router, "/projects/5/contact", url.Values{
		"subject": {"  Hello Ada  "},
		"message": {"  We loved your work.\nCan we talk?  "},
	}, cookie)

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusSeeOther)
	}
	if loc := rec.Header().Get("Location"); loc != "/projects/5?contacted=1" {
		t.Errorf("Location = %q, want /projects/5?contacted=1", loc)
	}
	if len(mail.sent) != 1 {
		t.Fatalf("sent emails = %d, want 1", len(mail.sent))
	}
	msg := mail.sent[0]
	if msg.To != "ada@example.com" {
		t.Errorf("To = %q, want ada@example.com", msg.To)
	}
	if msg.ReplyTo != "grace@example.com" {
		t.Errorf("ReplyTo = %q, want grace@example.com", msg.ReplyTo)
	}
	if msg.Subject != "Hello Ada" {
		t.Errorf("Subject = %q, want trimmed subject", msg.Subject)
	}
	for _, want := range []string{
		"Hi Ada Lovelace,",
		"Grace Hopper (grace@example.com)",
		`"Portfolio site"`,
		"We loved your work.",
		"Can we talk?",
		"Reply to this email",
	} {
		if !strings.Contains(msg.Body, want) {
			t.Errorf("email body missing %q:\n%s", want, msg.Body)
		}
	}
}

func TestContactPostValidation(t *testing.T) {
	tests := []struct {
		name    string
		form    url.Values
		wantErr []string
	}{
		{
			name:    "missing fields",
			form:    url.Values{"subject": {""}, "message": {"   "}},
			wantErr: []string{"Subject is required.", "Message is required."},
		},
		{
			name:    "subject newline",
			form:    url.Values{"subject": {"Hi\r\nBcc: evil@example.com"}, "message": {"hello"}},
			wantErr: []string{"Subject must be a single line."},
		},
		{
			name: "too long",
			form: url.Values{
				"subject": {strings.Repeat("a", maxContactSubjectLen+1)},
				"message": {strings.Repeat("b", maxContactMessageLen+1)},
			},
			wantErr: []string{
				"Subject must be 150 characters or fewer.",
				"Message must be 4000 characters or fewer.",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := &fakeStore{}
			seedContactProject(store)
			mail := &fakeMailer{}
			router := testRouterWithMail(t, store, mail)

			rec := postFormWithCookie(router, "/projects/5/contact", tt.form, recruiterSession(t, store))

			if rec.Code != http.StatusUnprocessableEntity {
				t.Fatalf("status = %d, want %d", rec.Code, http.StatusUnprocessableEntity)
			}
			body := rec.Body.String()
			for _, want := range tt.wantErr {
				if !strings.Contains(body, want) {
					t.Errorf("response missing %q", want)
				}
			}
			if len(mail.sent) != 0 {
				t.Errorf("sent %d emails on invalid form, want 0", len(mail.sent))
			}
		})
	}
}

func TestContactPostMailerError(t *testing.T) {
	store := &fakeStore{}
	seedContactProject(store)
	mail := &fakeMailer{err: errors.New("smtp down")}
	router := testRouterWithMail(t, store, mail)

	rec := postFormWithCookie(router, "/projects/5/contact", validContactValues(), recruiterSession(t, store))

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusInternalServerError)
	}
	if strings.Contains(rec.Body.String(), "smtp down") {
		t.Error("response leaked mailer error")
	}
}

func TestContactPostNotFound(t *testing.T) {
	store := &fakeStore{}
	mail := &fakeMailer{}
	router := testRouterWithMail(t, store, mail)

	rec := postFormWithCookie(router, "/projects/999/contact", validContactValues(), recruiterSession(t, store))

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusNotFound)
	}
	if len(mail.sent) != 0 {
		t.Errorf("sent %d emails for missing project, want 0", len(mail.sent))
	}
}

func TestProjectPageContactControls(t *testing.T) {
	store := &fakeStore{}
	seedContactProject(store)
	router := testRouter(t, store)

	t.Run("recruiter sees contact link and notice", func(t *testing.T) {
		cookie := recruiterSession(t, store)

		rec := getWithCookie(router, "/projects/5", cookie)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
		}
		body := rec.Body.String()
		if !strings.Contains(body, `href="/projects/5/contact"`) {
			t.Error("recruiter project page missing contact link")
		}
		if strings.Contains(body, "Your message was sent") {
			t.Error("project page shows sent notice without ?contacted=1")
		}

		rec = getWithCookie(router, "/projects/5?contacted=1", cookie)
		if !strings.Contains(rec.Body.String(), "Your message was sent to Ada Lovelace.") {
			t.Error("project page missing sent notice")
		}
	})

	t.Run("recruitee and anonymous do not see contact link", func(t *testing.T) {
		store2 := &fakeStore{}
		seedContactProject(store2)
		router2 := testRouter(t, store2)

		for name, cookie := range map[string]*http.Cookie{
			"anonymous": nil,
			"recruitee": recruiteeSession(t, store2, 1),
		} {
			body := getWithCookie(router2, "/projects/5", cookie).Body.String()
			if strings.Contains(body, `href="/projects/5/contact"`) {
				t.Errorf("%s project page shows contact link", name)
			}
			if strings.Contains(body, "Your message was sent") {
				t.Errorf("%s project page shows sent notice", name)
			}
		}
	})
}
