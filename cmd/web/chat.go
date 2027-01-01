package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/coder/websocket"
	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"

	"github.com/ajitstha42/go-showyourwork/internal/database"
)

const (
	maxChatMessageLen = 4000
	wsWriteTimeout    = 10 * time.Second
)

var chatMessagesEvent = []byte(`{"type":"messages"}`)

type messageForm struct {
	Body   string
	Errors map[string]string
}

// conversations lists the signed-in user's conversations, both as recruiter
// and as project owner, ordered by most recent activity.
func (app *application) conversations(c *gin.Context) {
	user, ok := currentUser(c)
	if !ok {
		app.serverError(c, errors.New("conversations: authenticated user missing from context"))
		return
	}

	list, err := app.queries.ListConversationsForUser(c.Request.Context(), user.ID)
	if err != nil {
		app.serverError(c, err)
		return
	}
	app.render(c, http.StatusOK, "conversations.tmpl", templateData{Conversations: list})
}

// startConversation creates (or reuses) the recruiter's conversation about a
// project and redirects to it.
func (app *application) startConversation(c *gin.Context) {
	user, ok := currentUser(c)
	if !ok {
		app.serverError(c, errors.New("start conversation: authenticated user missing from context"))
		return
	}

	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.String(http.StatusNotFound, "Project not found.")
		return
	}
	if _, err := app.queries.GetProject(c.Request.Context(), id); errors.Is(err, pgx.ErrNoRows) {
		c.String(http.StatusNotFound, "Project not found.")
		return
	} else if err != nil {
		app.serverError(c, err)
		return
	}

	conv, err := app.queries.GetOrCreateConversation(c.Request.Context(), database.GetOrCreateConversationParams{
		ProjectID:   id,
		RecruiterID: user.ID,
	})
	if err != nil {
		app.serverError(c, err)
		return
	}
	c.Redirect(http.StatusSeeOther, conversationPath(conv.ID))
}

func conversationPath(id int64) string {
	return "/conversations/" + strconv.FormatInt(id, 10)
}

// conversationForParticipant loads the :id conversation and returns it only
// when the signed-in user is its recruiter or the project's owner. It writes
// the 404/403/500 response itself when it cannot.
func (app *application) conversationForParticipant(c *gin.Context) (database.GetConversationRow, bool) {
	user, ok := currentUser(c)
	if !ok {
		app.serverError(c, errors.New("conversation: authenticated user missing from context"))
		return database.GetConversationRow{}, false
	}

	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.String(http.StatusNotFound, "Conversation not found.")
		return database.GetConversationRow{}, false
	}
	conv, err := app.queries.GetConversation(c.Request.Context(), id)
	if errors.Is(err, pgx.ErrNoRows) {
		c.String(http.StatusNotFound, "Conversation not found.")
		return database.GetConversationRow{}, false
	}
	if err != nil {
		app.serverError(c, err)
		return database.GetConversationRow{}, false
	}
	if user.ID != conv.RecruiterID && user.ID != conv.OwnerID {
		c.String(http.StatusForbidden, "Forbidden")
		return database.GetConversationRow{}, false
	}
	return conv, true
}

// viewConversation renders one conversation with its messages and send form.
func (app *application) viewConversation(c *gin.Context) {
	conv, ok := app.conversationForParticipant(c)
	if !ok {
		return
	}

	messages, err := app.queries.ListMessages(c.Request.Context(), conv.ID)
	if err != nil {
		app.serverError(c, err)
		return
	}
	app.render(c, http.StatusOK, "conversation.tmpl", templateData{
		Conversation: &conv,
		Messages:     messages,
		MessageForm:  messageForm{Errors: map[string]string{}},
	})
}

// conversationMessages renders just the messages partial, used for real-time
// refreshes of the open conversation.
func (app *application) conversationMessages(c *gin.Context) {
	conv, ok := app.conversationForParticipant(c)
	if !ok {
		return
	}

	messages, err := app.queries.ListMessages(c.Request.Context(), conv.ID)
	if err != nil {
		app.serverError(c, err)
		return
	}
	app.renderPartial(c, http.StatusOK, "conversation.tmpl", "messages", templateData{
		Conversation: &conv,
		Messages:     messages,
	})
}

// sendMessage stores a message from a participant and redirects back to the
// conversation.
func (app *application) sendMessage(c *gin.Context) {
	conv, ok := app.conversationForParticipant(c)
	if !ok {
		return
	}
	user, ok := currentUser(c)
	if !ok {
		app.serverError(c, errors.New("send message: authenticated user missing from context"))
		return
	}

	form := messageForm{Body: strings.TrimSpace(c.PostForm("body"))}
	form.Errors = validateMessage(form)
	if len(form.Errors) > 0 {
		messages, err := app.queries.ListMessages(c.Request.Context(), conv.ID)
		if err != nil {
			app.serverError(c, err)
			return
		}
		app.render(c, http.StatusUnprocessableEntity, "conversation.tmpl", templateData{
			Conversation: &conv,
			Messages:     messages,
			MessageForm:  form,
		})
		return
	}

	_, err := app.queries.CreateMessage(c.Request.Context(), database.CreateMessageParams{
		ConversationID: conv.ID,
		SenderID:       user.ID,
		Body:           form.Body,
	})
	if err != nil {
		app.serverError(c, err)
		return
	}

	app.hub.publish(conv.ID, chatMessagesEvent)
	c.Redirect(http.StatusSeeOther, conversationPath(conv.ID))
}

// conversationSocket upgrades a participant's request to a WebSocket and
// pushes refresh notifications for the conversation. Clients never send chat
// messages over the socket; POST remains the write path and carries CSRF.
func (app *application) conversationSocket(c *gin.Context) {
	conv, ok := app.conversationForParticipant(c)
	if !ok {
		return
	}

	// Accept's default origin check rejects cross-origin handshakes while
	// allowing the request's own host.
	conn, err := websocket.Accept(c.Writer, c.Request, nil)
	if err != nil {
		return
	}
	defer func() { _ = conn.Close(websocket.StatusNormalClosure, "") }()

	client, ok := app.hub.subscribe(conv.ID)
	if !ok {
		_ = conn.Close(websocket.StatusGoingAway, "server shutting down")
		return
	}
	defer app.hub.unsubscribe(client)

	// After Accept the hijacked request context is no longer reliable, so
	// derive a fresh lifetime from CloseRead, which also answers ping/pong and
	// cancels when the peer disconnects.
	ctx := conn.CloseRead(context.Background())

	writeCtx, cancel := context.WithTimeout(ctx, wsWriteTimeout)
	err = conn.Write(writeCtx, websocket.MessageText, chatMessagesEvent)
	cancel()
	if err != nil {
		return
	}

	for {
		select {
		case <-ctx.Done():
			return
		case payload, open := <-client.send:
			if !open {
				return
			}
			writeCtx, cancel := context.WithTimeout(ctx, wsWriteTimeout)
			err := conn.Write(writeCtx, websocket.MessageText, payload)
			cancel()
			if err != nil {
				return
			}
		}
	}
}

func validateMessage(form messageForm) map[string]string {
	errs := make(map[string]string)
	switch {
	case form.Body == "":
		errs["body"] = "Message is required."
	case utf8.RuneCountInString(form.Body) > maxChatMessageLen:
		errs["body"] = fmt.Sprintf("Message must be %d characters or fewer.", maxChatMessageLen)
	}
	return errs
}
