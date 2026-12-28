package main

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/ajitstha42/go-showyourwork/internal/auth"
	"github.com/ajitstha42/go-showyourwork/internal/database"
)

const invalidCredentialsMessage = "Email or password is incorrect."

type loginForm struct {
	Email  string
	Errors map[string]string
}

func (app *application) loginForm(c *gin.Context) {
	app.render(c, http.StatusOK, "login.tmpl", templateData{
		Form: loginForm{Errors: map[string]string{}},
	})
}

func (app *application) loginPost(c *gin.Context) {
	form := loginForm{Email: strings.TrimSpace(c.PostForm("email"))}
	password := c.PostForm("password")

	form.Errors = validateLogin(form, password)
	if len(form.Errors) > 0 {
		app.render(c, http.StatusUnprocessableEntity, "login.tmpl", templateData{Form: form})
		return
	}

	user, err := app.queries.GetUserByEmail(c.Request.Context(), form.Email)
	if errors.Is(err, pgx.ErrNoRows) {
		// Burn a bcrypt comparison so unknown emails and wrong passwords take
		// roughly the same time.
		auth.CheckPassword(password, auth.DummyPasswordHash)
		form.Errors = map[string]string{"form": invalidCredentialsMessage}
		app.render(c, http.StatusUnprocessableEntity, "login.tmpl", templateData{Form: form})
		return
	}
	if err != nil {
		app.serverError(c, err)
		return
	}
	if !auth.CheckPassword(password, user.PasswordHash) {
		form.Errors = map[string]string{"form": invalidCredentialsMessage}
		app.render(c, http.StatusUnprocessableEntity, "login.tmpl", templateData{Form: form})
		return
	}

	if err := app.queries.DeleteExpiredSessions(c.Request.Context()); err != nil {
		app.serverError(c, err)
		return
	}

	// Drop any previous session so every login gets a brand-new token.
	if oldToken, err := c.Cookie(sessionCookieName); err == nil && oldToken != "" {
		if err := app.queries.DeleteSession(c.Request.Context(), auth.HashSessionToken(oldToken)); err != nil {
			app.serverError(c, err)
			return
		}
	}

	token, tokenHash, err := auth.NewSessionToken()
	if err != nil {
		app.serverError(c, err)
		return
	}
	expiresAt := time.Now().Add(auth.SessionTTL)
	err = app.queries.CreateSession(c.Request.Context(), database.CreateSessionParams{
		TokenHash: tokenHash,
		UserID:    user.ID,
		ExpiresAt: pgtype.Timestamptz{Time: expiresAt, Valid: true},
	})
	if err != nil {
		app.serverError(c, err)
		return
	}

	app.setSessionCookie(c, token, expiresAt)
	c.Redirect(http.StatusSeeOther, "/")
}

func (app *application) logoutPost(c *gin.Context) {
	if token, err := c.Cookie(sessionCookieName); err == nil && token != "" {
		if err := app.queries.DeleteSession(c.Request.Context(), auth.HashSessionToken(token)); err != nil {
			app.serverError(c, err)
			return
		}
	}

	app.clearSessionCookie(c)
	c.Redirect(http.StatusSeeOther, "/")
}

func validateLogin(form loginForm, password string) map[string]string {
	errs := make(map[string]string)
	if form.Email == "" {
		errs["email"] = "Email is required."
	}
	if password == "" {
		errs["password"] = "Password is required."
	}
	return errs
}
