package main

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"

	"github.com/ajitstha42/go-showyourwork/internal/database"
)

const (
	maxTitleLen       = 120
	maxDescriptionLen = 5000
	feedPageSize      = 9
	maxFeedPage       = 1000
)

type projectForm struct {
	Title       string
	Description string
	Errors      map[string]string
}

// newProjectForm renders the form for creating a project. Only recruitees
// reach it because the route is wrapped in requireRole(roleRecruitee).
func (app *application) newProjectForm(c *gin.Context) {
	app.render(c, http.StatusOK, "project_new.tmpl", templateData{
		Form: projectForm{Errors: map[string]string{}},
	})
}

func (app *application) createProjectPost(c *gin.Context) {
	user, ok := currentUser(c)
	if !ok {
		app.serverError(c, errors.New("create project: authenticated user missing from context"))
		return
	}

	form := projectForm{
		Title:       strings.TrimSpace(c.PostForm("title")),
		Description: strings.TrimSpace(c.PostForm("description")),
	}
	form.Errors = validateProject(form)
	if len(form.Errors) > 0 {
		app.render(c, http.StatusUnprocessableEntity, "project_new.tmpl", templateData{Form: form})
		return
	}

	project, err := app.queries.CreateProject(c.Request.Context(), database.CreateProjectParams{
		UserID:      user.ID,
		Title:       form.Title,
		Description: form.Description,
	})
	if err != nil {
		app.serverError(c, err)
		return
	}

	c.Redirect(http.StatusSeeOther, "/projects/"+strconv.FormatInt(project.ID, 10))
}

// listProjects renders the project feed. It reads the search query and page
// from the URL so the same handler serves plain page loads and htmx swaps.
// Pages are cumulative: page N returns the first N*feedPageSize rows, which
// makes replacing the #feed-results block append more cards in one swap.
func (app *application) listProjects(c *gin.Context) {
	query := strings.TrimSpace(c.Query("q"))
	page := 1
	if raw := c.Query("page"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			page = n
		}
	}
	if page > maxFeedPage {
		page = maxFeedPage
	}

	limit := int64(page*feedPageSize + 1)
	projects, err := app.queries.ListProjects(c.Request.Context(), database.ListProjectsParams{
		Query:      query,
		LimitCount: limit,
	})
	if err != nil {
		app.serverError(c, err)
		return
	}

	hasMore := len(projects) > page*feedPageSize
	if hasMore {
		projects = projects[:page*feedPageSize]
	}

	nextURL := ""
	if hasMore {
		params := url.Values{}
		params.Set("page", strconv.Itoa(page+1))
		if query != "" {
			params.Set("q", query)
		}
		nextURL = "/projects?" + params.Encode()
	}

	app.render(c, http.StatusOK, "projects.tmpl", templateData{
		Projects: projects,
		Query:    query,
		NextURL:  nextURL,
	})
}

func (app *application) viewProject(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.String(http.StatusNotFound, "Project not found.")
		return
	}

	project, err := app.queries.GetProject(c.Request.Context(), id)
	if errors.Is(err, pgx.ErrNoRows) {
		c.String(http.StatusNotFound, "Project not found.")
		return
	}
	if err != nil {
		app.serverError(c, err)
		return
	}

	mediaList, err := app.queries.ListMediaByProject(c.Request.Context(), project.ID)
	if err != nil {
		app.serverError(c, err)
		return
	}
	app.render(c, http.StatusOK, "project.tmpl", templateData{
		Project:   &project,
		Media:     mediaList,
		Contacted: c.Query("contacted") == "1",
	})
}

// editProjectForm renders the edit form prefilled with the current values.
// Only the project's owner reaches it, via requireRole + requireProjectOwner.
func (app *application) editProjectForm(c *gin.Context) {
	project, ok := currentProject(c)
	if !ok {
		app.serverError(c, errors.New("edit project: project missing from context"))
		return
	}
	app.render(c, http.StatusOK, "project_edit.tmpl", templateData{
		Project: &project,
		Form: projectForm{
			Title:       project.Title,
			Description: project.Description,
			Errors:      map[string]string{},
		},
	})
}

func (app *application) updateProjectPost(c *gin.Context) {
	project, ok := currentProject(c)
	if !ok {
		app.serverError(c, errors.New("update project: project missing from context"))
		return
	}
	user, ok := currentUser(c)
	if !ok {
		app.serverError(c, errors.New("update project: authenticated user missing from context"))
		return
	}

	form := projectForm{
		Title:       strings.TrimSpace(c.PostForm("title")),
		Description: strings.TrimSpace(c.PostForm("description")),
	}
	form.Errors = validateProject(form)
	if len(form.Errors) > 0 {
		app.render(c, http.StatusUnprocessableEntity, "project_edit.tmpl", templateData{Project: &project, Form: form})
		return
	}

	_, err := app.queries.UpdateProject(c.Request.Context(), database.UpdateProjectParams{
		ID:          project.ID,
		Title:       form.Title,
		Description: form.Description,
		UserID:      user.ID,
	})
	if err != nil {
		app.serverError(c, err)
		return
	}

	c.Redirect(http.StatusSeeOther, "/projects/"+strconv.FormatInt(project.ID, 10))
}

// deleteProjectPost removes the project row (media rows cascade) and then
// best-effort deletes the stored media objects. Metadata is deleted first so
// an object-store failure cannot leave a half-deleted project visible; any
// stray objects are logged for cleanup.
func (app *application) deleteProjectPost(c *gin.Context) {
	project, ok := currentProject(c)
	if !ok {
		app.serverError(c, errors.New("delete project: project missing from context"))
		return
	}

	mediaList, err := app.queries.ListMediaByProject(c.Request.Context(), project.ID)
	if err != nil {
		app.serverError(c, err)
		return
	}

	if err := app.queries.DeleteProject(c.Request.Context(), database.DeleteProjectParams{
		ID:     project.ID,
		UserID: project.UserID,
	}); err != nil {
		app.serverError(c, err)
		return
	}

	for _, media := range mediaList {
		if err := app.media.Delete(c.Request.Context(), media.StorageKey); err != nil {
			log.Printf("web: delete project %d media object %q: %v", project.ID, media.StorageKey, err)
		}
	}

	c.Redirect(http.StatusSeeOther, "/projects")
}

func validateProject(form projectForm) map[string]string {
	errs := make(map[string]string)

	switch {
	case form.Title == "":
		errs["title"] = "Title is required."
	case len(form.Title) > maxTitleLen:
		errs["title"] = fmt.Sprintf("Title must be %d characters or fewer.", maxTitleLen)
	}

	if len(form.Description) > maxDescriptionLen {
		errs["description"] = fmt.Sprintf("Description must be %d characters or fewer.", maxDescriptionLen)
	}

	return errs
}
