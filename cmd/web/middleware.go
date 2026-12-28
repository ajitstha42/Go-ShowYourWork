package main

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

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
