package main

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
)

// account relies on requireAuth having attached the user to the context.
func (app *application) account(c *gin.Context) {
	if _, ok := currentUser(c); !ok {
		app.serverError(c, errors.New("account: authenticated user missing from context"))
		return
	}
	app.render(c, http.StatusOK, "account.tmpl", templateData{})
}
