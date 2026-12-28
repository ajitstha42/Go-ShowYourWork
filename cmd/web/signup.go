package main

import (
	"errors"
	"net/http"
	"net/mail"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/ajitstha42/go-showyourwork/internal/auth"
	"github.com/ajitstha42/go-showyourwork/internal/database"
)

const (
	roleRecruitee = "recruitee"
	roleRecruiter = "recruiter"
)

type signupForm struct {
	Name   string
	Email  string
	Role   string
	Errors map[string]string
}

func (app *application) signupForm(c *gin.Context) {
	app.render(c, http.StatusOK, "signup.tmpl", templateData{
		Form: signupForm{Errors: map[string]string{}},
	})
}

func (app *application) signupPost(c *gin.Context) {
	form := signupForm{
		Name:  strings.TrimSpace(c.PostForm("name")),
		Email: strings.TrimSpace(c.PostForm("email")),
		Role:  strings.TrimSpace(c.PostForm("role")),
	}
	password := c.PostForm("password")

	form.Errors = validateSignup(form, password)
	if len(form.Errors) > 0 {
		app.render(c, http.StatusUnprocessableEntity, "signup.tmpl", templateData{Form: form})
		return
	}

	hash, err := auth.HashPassword(password)
	if err != nil {
		app.serverError(c, err)
		return
	}

	_, err = app.queries.CreateUser(c.Request.Context(), database.CreateUserParams{
		Email:        form.Email,
		PasswordHash: hash,
		Name:         form.Name,
		Role:         form.Role,
	})
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			form.Errors = map[string]string{"email": "An account with this email already exists."}
			app.render(c, http.StatusUnprocessableEntity, "signup.tmpl", templateData{Form: form})
			return
		}
		app.serverError(c, err)
		return
	}

	c.Redirect(http.StatusSeeOther, "/")
}

func validateSignup(form signupForm, password string) map[string]string {
	errs := make(map[string]string)

	switch {
	case form.Name == "":
		errs["name"] = "Name is required."
	case len(form.Name) > 100:
		errs["name"] = "Name must be 100 characters or fewer."
	}

	switch {
	case form.Email == "":
		errs["email"] = "Email is required."
	case len(form.Email) > 254:
		errs["email"] = "Email must be 254 characters or fewer."
	case !validEmail(form.Email):
		errs["email"] = "Enter a valid email address."
	}

	if form.Role != roleRecruitee && form.Role != roleRecruiter {
		errs["role"] = "Choose recruitee or recruiter."
	}

	if err := auth.ValidatePassword(password); err != nil {
		errs["password"] = err.Error()
	}

	return errs
}

func validEmail(s string) bool {
	addr, err := mail.ParseAddress(s)
	return err == nil && addr.Address == s
}
