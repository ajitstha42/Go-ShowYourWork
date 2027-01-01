package main

import (
	"bytes"
	"fmt"
	"html/template"
	"io/fs"
	"path"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/ajitstha42/go-showyourwork/internal/database"
	"github.com/ajitstha42/go-showyourwork/ui"
)

// templateData is the single view model passed to every page.
type templateData struct {
	CurrentUser *sessionUser
	Form        any
	Projects    []database.ListProjectsRow
	Project     *database.GetProjectRow
	Media       []database.Medium
	UploadError string
	Query       string
	NextURL     string
	Contacted   bool
	CSRFToken   string

	Conversations []database.ListConversationsForUserRow
	Conversation  *database.GetConversationRow
	Messages      []database.ListMessagesRow
	MessageForm   messageForm
}

func formatDate(t pgtype.Timestamptz) string {
	if !t.Valid {
		return ""
	}
	return t.Time.Format("Jan 2, 2006")
}

// excerpt collapses whitespace and truncates s to at most max runes.
func excerpt(s string, max int) string {
	s = strings.Join(strings.Fields(s), " ")
	if max <= 0 {
		return ""
	}
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return strings.TrimSpace(string(r[:max])) + "…"
}

var templateFuncs = template.FuncMap{
	"formatDate": formatDate,
	"excerpt":    excerpt,
}

// newTemplateCache parses one template set per page: base + partials + page.
// Parsing happens once at startup so broken templates fail fast.
func newTemplateCache() (map[string]*template.Template, error) {
	cache := make(map[string]*template.Template)

	pages, err := fs.Glob(ui.Files, "html/pages/*.tmpl")
	if err != nil {
		return nil, fmt.Errorf("glob pages: %w", err)
	}
	for _, page := range pages {
		name := path.Base(page)
		ts, err := template.New(name).Funcs(templateFuncs).ParseFS(ui.Files, "html/base.tmpl", "html/partials/*.tmpl", page)
		if err != nil {
			return nil, fmt.Errorf("parse template %s: %w", name, err)
		}
		cache[name] = ts
	}
	return cache, nil
}

// render executes a full page template (base layout) into a buffer first, so
// a template error produces a clean 500 instead of a half-written 200 response.
func (app *application) render(c *gin.Context, status int, page string, data templateData) {
	app.renderTemplate(c, status, page, "base", data)
}

// renderPartial executes a named template from a page's set, for htmx and
// WebSocket refreshes of a fragment.
func (app *application) renderPartial(c *gin.Context, status int, page, name string, data templateData) {
	app.renderTemplate(c, status, page, name, data)
}

func (app *application) renderTemplate(c *gin.Context, status int, page, name string, data templateData) {
	if data.CurrentUser == nil {
		if user, ok := currentUser(c); ok {
			data.CurrentUser = &user
		}
	}
	if data.CSRFToken == "" {
		if token, ok := currentCSRFToken(c); ok {
			data.CSRFToken = token
		}
	}

	ts, ok := app.templates[page]
	if !ok {
		app.serverError(c, fmt.Errorf("template %q does not exist", page))
		return
	}

	buf := new(bytes.Buffer)
	if err := ts.ExecuteTemplate(buf, name, data); err != nil {
		app.serverError(c, err)
		return
	}

	c.Data(status, "text/html; charset=utf-8", buf.Bytes())
}
