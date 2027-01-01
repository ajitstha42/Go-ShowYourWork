package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"golang.org/x/crypto/bcrypt"
)

func validSignupValues() url.Values {
	return url.Values{
		"name":     {"Ada Lovelace"},
		"email":    {"ada@example.com"},
		"role":     {"recruitee"},
		"password": {"correct horse battery"},
	}
}

func postForm(router http.Handler, path string, form url.Values) *httptest.ResponseRecorder {
	values := url.Values{}
	for k, v := range form {
		values[k] = append([]string(nil), v...)
	}
	if values.Get(csrfFieldName) == "" {
		values.Set(csrfFieldName, testCSRFToken)
	}

	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(values.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(csrfCookie())
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func TestSignupFormGET(t *testing.T) {
	router := testRouter(t, &fakeStore{})

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/signup", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	body := rec.Body.String()
	for _, want := range []string{`action="/signup"`, `name="password"`, `value="recruitee"`, `value="recruiter"`} {
		if !strings.Contains(body, want) {
			t.Errorf("signup form missing %q", want)
		}
	}
}

func TestSignupPostValid(t *testing.T) {
	store := &fakeStore{}
	router := testRouter(t, store)

	rec := postForm(router, "/signup", validSignupValues())

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusSeeOther)
	}
	if loc := rec.Header().Get("Location"); loc != "/" {
		t.Errorf("Location = %q, want %q", loc, "/")
	}
	if len(store.created) != 1 {
		t.Fatalf("CreateUser calls = %d, want 1", len(store.created))
	}

	arg := store.created[0]
	if arg.Name != "Ada Lovelace" {
		t.Errorf("Name = %q, want Ada Lovelace", arg.Name)
	}
	if arg.Email != "ada@example.com" {
		t.Errorf("Email = %q, want ada@example.com", arg.Email)
	}
	if arg.Role != roleRecruitee {
		t.Errorf("Role = %q, want %q", arg.Role, roleRecruitee)
	}
	if arg.PasswordHash == "correct horse battery" {
		t.Fatal("stored password is plaintext")
	}
	if err := bcrypt.CompareHashAndPassword([]byte(arg.PasswordHash), []byte("correct horse battery")); err != nil {
		t.Fatalf("stored password hash does not match password: %v", err)
	}
}

func TestSignupPostValidationErrors(t *testing.T) {
	store := &fakeStore{}
	router := testRouter(t, store)

	rec := postForm(router, "/signup", url.Values{
		"name":     {""},
		"email":    {"not-an-email"},
		"role":     {"admin"},
		"password": {"tiny"},
	})

	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusUnprocessableEntity)
	}
	body := rec.Body.String()
	for _, want := range []string{
		"Name is required.",
		"Enter a valid email address.",
		"Choose recruitee or recruiter.",
		"Password must be at least 8 characters.",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("response missing %q", want)
		}
	}
	if strings.Contains(body, "tiny") {
		t.Errorf("response reflects password value")
	}
	if len(store.created) != 0 {
		t.Errorf("CreateUser calls = %d, want 0", len(store.created))
	}
}

func TestSignupPostDuplicateEmail(t *testing.T) {
	store := &fakeStore{createErr: &pgconn.PgError{Code: "23505"}}
	router := testRouter(t, store)

	rec := postForm(router, "/signup", validSignupValues())

	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusUnprocessableEntity)
	}
	if !strings.Contains(rec.Body.String(), "An account with this email already exists.") {
		t.Errorf("response missing duplicate-email message")
	}
	if len(store.created) != 0 {
		t.Errorf("CreateUser calls = %d, want 0", len(store.created))
	}
}

func TestSignupPostInternalError(t *testing.T) {
	store := &fakeStore{createErr: errors.New("db exploded")}
	router := testRouter(t, store)

	rec := postForm(router, "/signup", validSignupValues())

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

func TestValidateSignupAllowsBothRoles(t *testing.T) {
	for _, role := range []string{roleRecruitee, roleRecruiter} {
		form := signupForm{Name: "Ada", Email: "ada@example.com", Role: role}
		if errs := validateSignup(form, "longenoughpassword"); len(errs) != 0 {
			t.Errorf("role %q errors = %v, want none", role, errs)
		}
	}
}
