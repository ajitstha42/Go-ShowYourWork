package main

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

// newRouter builds a fresh gin engine and registers every route on it.
// Building a new engine per call keeps tests isolated and avoids a global.
func newRouter() *gin.Engine {
	r := gin.New()

	r.GET("/healthz", healthz)

	return r
}

// healthz reports that the process is up and serving requests.
func healthz(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"status": "ok"})
}
