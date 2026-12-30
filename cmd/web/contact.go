package main

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"

	"github.com/ajitstha42/go-showyourwork/internal/database"
	"github.com/ajitstha42/go-showyourwork/internal/mailer"
)

const (
	maxContactSubjectLen = 150
	maxContactMessageLen = 4000
)

type contactForm struct {
	Subject string
	Message string
	Errors  map[string]string
}

// contactForm renders the recruiter contact form prefilled with a subject.
// Only recruiters reach it because the route is wrapped in requireRole.
func (app *application) contactForm(c *gin.Context) {
	project, ok := app.projectForContact(c)
	if !ok {
		return
	}
	app.render(c, http.StatusOK, "contact.tmpl", templateData{
		Project: &project,
		Form: contactForm{
			Subject: defaultContactSubject(project.Title),
			Errors:  map[string]string{},
		},
	})
}

// contactPost validates the form and sends a plain-text email to the project's
// author with Reply-To set to the recruiter.
func (app *application) contactPost(c *gin.Context) {
	project, ok := app.projectForContact(c)
	if !ok {
		return
	}
	user, ok := currentUser(c)
	if !ok {
		app.serverError(c, errors.New("contact: authenticated user missing from context"))
		return
	}

	form := contactForm{
		Subject: strings.TrimSpace(c.PostForm("subject")),
		Message: strings.TrimSpace(c.PostForm("message")),
	}
	form.Errors = validateContact(form)
	if len(form.Errors) > 0 {
		app.render(c, http.StatusUnprocessableEntity, "contact.tmpl", templateData{Project: &project, Form: form})
		return
	}

	err := app.mail.Send(c.Request.Context(), mailer.Message{
		To:      project.AuthorEmail,
		ReplyTo: user.Email,
		Subject: form.Subject,
		Body:    contactEmailBody(project, user, form.Message),
	})
	if err != nil {
		app.serverError(c, fmt.Errorf("send contact email: %w", err))
		return
	}

	c.Redirect(http.StatusSeeOther, "/projects/"+strconv.FormatInt(project.ID, 10)+"?contacted=1")
}

// projectForContact loads the project named by the :id parameter, writing a
// 404 or 500 response itself when it cannot.
func (app *application) projectForContact(c *gin.Context) (database.GetProjectRow, bool) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.String(http.StatusNotFound, "Project not found.")
		return database.GetProjectRow{}, false
	}

	project, err := app.queries.GetProject(c.Request.Context(), id)
	if errors.Is(err, pgx.ErrNoRows) {
		c.String(http.StatusNotFound, "Project not found.")
		return database.GetProjectRow{}, false
	}
	if err != nil {
		app.serverError(c, err)
		return database.GetProjectRow{}, false
	}
	return project, true
}

func defaultContactSubject(projectTitle string) string {
	return "About " + projectTitle
}

func validateContact(form contactForm) map[string]string {
	errs := make(map[string]string)

	switch {
	case form.Subject == "":
		errs["subject"] = "Subject is required."
	case strings.ContainsAny(form.Subject, "\r\n"):
		errs["subject"] = "Subject must be a single line."
	case utf8.RuneCountInString(form.Subject) > maxContactSubjectLen:
		errs["subject"] = fmt.Sprintf("Subject must be %d characters or fewer.", maxContactSubjectLen)
	}

	switch {
	case form.Message == "":
		errs["message"] = "Message is required."
	case utf8.RuneCountInString(form.Message) > maxContactMessageLen:
		errs["message"] = fmt.Sprintf("Message must be %d characters or fewer.", maxContactMessageLen)
	}

	return errs
}

func contactEmailBody(project database.GetProjectRow, sender sessionUser, message string) string {
	return fmt.Sprintf(
		"Hi %s,\n\n%s (%s) sent you a message about %q on ShowYourWork:\n\n%s\n\nReply to this email to get back to %s.\n",
		project.AuthorName, sender.Name, sender.Email, project.Title, message, sender.Name,
	)
}
