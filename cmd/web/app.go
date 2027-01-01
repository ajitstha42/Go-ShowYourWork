package main

import (
	"context"
	"html/template"
	"io"

	"github.com/ajitstha42/go-showyourwork/internal/database"
	"github.com/ajitstha42/go-showyourwork/internal/mailer"
	"github.com/ajitstha42/go-showyourwork/internal/storage"
)

// dataStore is the subset of the sqlc-generated *database.Queries that
// handlers depend on. *database.Queries satisfies it.
type dataStore interface {
	Ping(ctx context.Context) (int32, error)
	CreateUser(ctx context.Context, arg database.CreateUserParams) (database.CreateUserRow, error)
	GetUserByEmail(ctx context.Context, email string) (database.GetUserByEmailRow, error)
	CreateSession(ctx context.Context, arg database.CreateSessionParams) error
	GetSessionUser(ctx context.Context, tokenHash []byte) (database.GetSessionUserRow, error)
	DeleteSession(ctx context.Context, tokenHash []byte) error
	DeleteExpiredSessions(ctx context.Context) error
	CreateProject(ctx context.Context, arg database.CreateProjectParams) (database.Project, error)
	GetProject(ctx context.Context, id int64) (database.GetProjectRow, error)
	ListProjects(ctx context.Context, arg database.ListProjectsParams) ([]database.ListProjectsRow, error)
	UpdateProject(ctx context.Context, arg database.UpdateProjectParams) (database.Project, error)
	DeleteProject(ctx context.Context, arg database.DeleteProjectParams) error
	CreateMedia(ctx context.Context, arg database.CreateMediaParams) (database.Medium, error)
	ListMediaByProject(ctx context.Context, projectID int64) ([]database.Medium, error)
	GetMedia(ctx context.Context, id int64) (database.Medium, error)
	DeleteMedia(ctx context.Context, arg database.DeleteMediaParams) error
	GetOrCreateConversation(ctx context.Context, arg database.GetOrCreateConversationParams) (database.Conversation, error)
	GetConversation(ctx context.Context, id int64) (database.GetConversationRow, error)
	ListConversationsForUser(ctx context.Context, recruiterID int64) ([]database.ListConversationsForUserRow, error)
	CreateMessage(ctx context.Context, arg database.CreateMessageParams) (database.Message, error)
	ListMessages(ctx context.Context, conversationID int64) ([]database.ListMessagesRow, error)
}

// mediaStore is the subset of the object store that handlers depend on.
// *storage.S3 satisfies it.
type mediaStore interface {
	Put(ctx context.Context, key, contentType string, body io.Reader, size int64) error
	Get(ctx context.Context, key, rangeHeader string) (*storage.Object, error)
	Delete(ctx context.Context, key string) error
}

// emailSender is the subset of the mailer that handlers depend on.
// *mailer.SMTP and *mailer.Log satisfy it.
type emailSender interface {
	Send(ctx context.Context, msg mailer.Message) error
}

// application holds the shared dependencies passed to handlers.
type application struct {
	queries       dataStore
	media         mediaStore
	mail          emailSender
	hub           *chatHub
	templates     map[string]*template.Template
	secureCookies bool
}
