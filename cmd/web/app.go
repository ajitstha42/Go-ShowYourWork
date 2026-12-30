package main

import (
	"context"
	"html/template"

	"github.com/ajitstha42/go-showyourwork/internal/database"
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
	ListProjects(ctx context.Context) ([]database.ListProjectsRow, error)
}

// application holds the shared dependencies passed to handlers.
type application struct {
	queries       dataStore
	templates     map[string]*template.Template
	secureCookies bool
}
