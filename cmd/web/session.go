package main

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"

	"github.com/ajitstha42/go-showyourwork/internal/auth"
)

const sessionCookieName = "session"

// contextKey is an unexported type for request-scoped context values so it
// cannot collide with keys from other packages.
type contextKey string

const currentUserKey contextKey = "currentUser"

type sessionUser struct {
	ID    int64
	Email string
	Name  string
	Role  string
}

// loadSession reads the session cookie, looks up the session in the database,
// and attaches the authenticated user to the request context.
func (app *application) loadSession(c *gin.Context) {
	token, err := c.Cookie(sessionCookieName)
	if err != nil || token == "" {
		c.Next()
		return
	}

	row, err := app.queries.GetSessionUser(c.Request.Context(), auth.HashSessionToken(token))
	if errors.Is(err, pgx.ErrNoRows) {
		// Unknown or expired session: drop the stale cookie and continue as
		// an anonymous visitor.
		app.clearSessionCookie(c)
		c.Next()
		return
	}
	if err != nil {
		app.serverError(c, err)
		c.Abort()
		return
	}

	user := sessionUser{
		ID:    row.ID,
		Email: row.Email,
		Name:  row.Name,
		Role:  row.Role,
	}
	ctx := context.WithValue(c.Request.Context(), currentUserKey, user)
	c.Request = c.Request.WithContext(ctx)
	c.Next()
}

// currentUser returns the authenticated user attached by loadSession.
func currentUser(c *gin.Context) (sessionUser, bool) {
	user, ok := c.Request.Context().Value(currentUserKey).(sessionUser)
	return user, ok
}

// setSessionCookie writes the session cookie. The cookie carries only the
// random token; the token hash is what the database stores.
func (app *application) setSessionCookie(c *gin.Context, token string, expires time.Time) {
	http.SetCookie(c.Writer, &http.Cookie{
		Name:     sessionCookieName,
		Value:    token,
		Path:     "/",
		Expires:  expires,
		MaxAge:   int(auth.SessionTTL / time.Second),
		HttpOnly: true,
		Secure:   app.secureCookies,
		SameSite: http.SameSiteLaxMode,
	})
}

// clearSessionCookie tells the browser to delete the session cookie.
func (app *application) clearSessionCookie(c *gin.Context) {
	http.SetCookie(c.Writer, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		Expires:  time.Unix(0, 0),
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   app.secureCookies,
		SameSite: http.SameSiteLaxMode,
	})
}
