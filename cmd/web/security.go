package main

import "github.com/gin-gonic/gin"

const contentSecurityPolicy = "default-src 'self'; img-src 'self'; media-src 'self'; " +
	"script-src 'self'; style-src 'self'; object-src 'none'; base-uri 'none'; " +
	"form-action 'self'; frame-ancestors 'none'"

// securityHeaders sets conservative browser security headers on every
// response. HSTS is only sent in production, where TLS is terminated in front
// of the app.
func (app *application) securityHeaders(c *gin.Context) {
	h := c.Writer.Header()
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
	h.Set("Content-Security-Policy", contentSecurityPolicy)
	if app.secureCookies {
		h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
	}
	c.Next()
}
