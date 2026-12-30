package main

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"

	"github.com/ajitstha42/go-showyourwork/internal/database"
)

const currentProjectKey contextKey = "currentProject"

// requireAuth is a guard middleware: it stops anonymous requests by
// redirecting to /login. It relies on loadSession having run first.
// Protected responses are marked no-store so private pages are not cached.
func (app *application) requireAuth(c *gin.Context) {
	c.Header("Cache-Control", "no-store")

	if _, ok := currentUser(c); !ok {
		c.Redirect(http.StatusSeeOther, "/login")
		c.Abort()
		return
	}

	c.Next()
}

// requireRole returns a guard middleware that allows only authenticated users
// with the given role. Anonymous requests are redirected to /login; signed-in
// users with another role get 403 Forbidden.
func (app *application) requireRole(role string) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")

		user, ok := currentUser(c)
		if !ok {
			c.Redirect(http.StatusSeeOther, "/login")
			c.Abort()
			return
		}
		if user.Role != role {
			c.String(http.StatusForbidden, "Forbidden")
			c.Abort()
			return
		}

		c.Next()
	}
}

// requireProjectOwner loads the project named by the :id route parameter and
// continues only for its owner. It is chained after requireRole, which has
// already rejected anonymous and wrong-role requests. Unknown projects get
// 404 and other signed-in users get 403. The loaded project is attached to
// the request context so handlers need not fetch it again.
func (app *application) requireProjectOwner(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.String(http.StatusNotFound, "Project not found.")
		c.Abort()
		return
	}

	project, err := app.queries.GetProject(c.Request.Context(), id)
	if errors.Is(err, pgx.ErrNoRows) {
		c.String(http.StatusNotFound, "Project not found.")
		c.Abort()
		return
	}
	if err != nil {
		app.serverError(c, err)
		c.Abort()
		return
	}

	user, ok := currentUser(c)
	if !ok {
		c.Redirect(http.StatusSeeOther, "/login")
		c.Abort()
		return
	}
	if project.UserID != user.ID {
		c.String(http.StatusForbidden, "Forbidden")
		c.Abort()
		return
	}

	ctx := context.WithValue(c.Request.Context(), currentProjectKey, project)
	c.Request = c.Request.WithContext(ctx)
	c.Next()
}

// currentProject returns the project attached by requireProjectOwner.
func currentProject(c *gin.Context) (database.GetProjectRow, bool) {
	project, ok := c.Request.Context().Value(currentProjectKey).(database.GetProjectRow)
	return project, ok
}
