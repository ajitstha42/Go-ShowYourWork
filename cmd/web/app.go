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
}

// application holds the shared dependencies passed to handlers.
type application struct {
	queries   dataStore
	templates map[string]*template.Template
}
