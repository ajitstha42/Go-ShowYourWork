package main

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

// routes builds a fresh gin engine and registers every route on it.
// Building a new engine per call keeps tests isolated and avoids a global.
func (app *application) routes() *gin.Engine {
	r := gin.New()

	r.GET("/healthz", healthz)
	r.GET("/readyz", app.readyz)

	return r
}

// healthz reports that the process is up and serving requests.
func healthz(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"status": "ok"})
}

// readyz reports whether the database is reachable.
func (app *application) readyz(c *gin.Context) {
	if _, err := app.queries.Ping(c.Request.Context()); err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"status": "unavailable"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "ok"})
}
