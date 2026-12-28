package main

import "context"

// pinger is the narrow consumer-side interface the readiness handler needs.
// *database.Queries satisfies it.
type pinger interface {
	Ping(ctx context.Context) (int32, error)
}

// application holds the shared dependencies passed to handlers.
type application struct {
	queries pinger
}
