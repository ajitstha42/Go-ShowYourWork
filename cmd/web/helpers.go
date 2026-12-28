package main

import (
	"log"
	"net/http"

	"github.com/gin-gonic/gin"
)

// serverError logs the real error and returns a generic 500 response.
func (app *application) serverError(c *gin.Context, err error) {
	log.Printf("web: %v", err)
	c.String(http.StatusInternalServerError, "Something went wrong.")
}
