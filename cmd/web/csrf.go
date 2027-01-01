package main

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

const (
	csrfCookieName = "csrf_token"
	csrfFieldName  = "csrf_token"
	csrfHeaderName = "X-CSRF-Token"
	csrfTokenBytes = 32
	maxFormBytes   = 1 << 20 // 1 MiB cap for non-upload POST bodies
)

const csrfTokenKey contextKey = "csrfToken"

// csrf protects unsafe requests with a double-submit cookie token. Safe
// requests get a new token cookie when they do not have one yet; unsafe
// requests must send the same token in the form field (or X-CSRF-Token
// header) as the cookie. Non-multipart bodies are capped at 1 MiB and parsed
// here; multipart uploads validate the token in their handler after bounding
// and parsing the body themselves.
func (app *application) csrf(c *gin.Context) {
	safe := isSafeMethod(c.Request.Method)

	token, err := c.Cookie(csrfCookieName)
	if err != nil || token == "" {
		if !safe {
			c.String(http.StatusForbidden, "Invalid CSRF token.")
			c.Abort()
			return
		}
		token, err = newCSRFToken()
		if err != nil {
			app.serverError(c, err)
			c.Abort()
			return
		}
		http.SetCookie(c.Writer, &http.Cookie{
			Name:     csrfCookieName,
			Value:    token,
			Path:     "/",
			HttpOnly: true,
			Secure:   app.secureCookies,
			SameSite: http.SameSiteLaxMode,
		})
	}

	ctx := context.WithValue(c.Request.Context(), csrfTokenKey, token)
	c.Request = c.Request.WithContext(ctx)

	if safe {
		c.Next()
		return
	}

	contentType := c.GetHeader("Content-Type")
	if strings.HasPrefix(contentType, "multipart/form-data") {
		c.Next()
		return
	}

	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxFormBytes)
	if err := c.Request.ParseForm(); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			c.String(http.StatusRequestEntityTooLarge, "Request too large.")
			c.Abort()
			return
		}
		c.String(http.StatusBadRequest, "Bad request.")
		c.Abort()
		return
	}

	if !validCSRFToken(token, c.GetHeader(csrfHeaderName), c.Request.PostFormValue(csrfFieldName)) {
		c.String(http.StatusForbidden, "Invalid CSRF token.")
		c.Abort()
		return
	}

	c.Next()
}

func isSafeMethod(method string) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions, http.MethodTrace:
		return true
	default:
		return false
	}
}

func newCSRFToken() (string, error) {
	b := make([]byte, csrfTokenBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// validCSRFToken compares the submitted token (header preferred over form
// field) with the cookie token in constant time.
func validCSRFToken(want, headerToken, formToken string) bool {
	if want == "" {
		return false
	}
	got := headerToken
	if got == "" {
		got = formToken
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
}

// csrfTokenValid checks the request's CSRF token against the context token set
// by the csrf middleware. Upload handlers call it after parsing the multipart
// body so the hidden field is available.
func csrfTokenValid(c *gin.Context, formToken string) bool {
	want, _ := currentCSRFToken(c)
	return validCSRFToken(want, c.GetHeader(csrfHeaderName), formToken)
}

// currentCSRFToken returns the CSRF token attached by the csrf middleware.
func currentCSRFToken(c *gin.Context) (string, bool) {
	token, ok := c.Request.Context().Value(csrfTokenKey).(string)
	return token, ok
}
