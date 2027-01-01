// Command web starts the ShowYourWork HTTP server.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ajitstha42/go-showyourwork/internal/config"
	"github.com/ajitstha42/go-showyourwork/internal/database"
	"github.com/ajitstha42/go-showyourwork/internal/mailer"
	"github.com/ajitstha42/go-showyourwork/internal/storage"
)

const (
	serverReadHeaderTimeout = 5 * time.Second
	serverReadTimeout       = 2 * time.Minute
	serverWriteTimeout      = 2 * time.Minute
	serverIdleTimeout       = 60 * time.Second
	shutdownTimeout         = 10 * time.Second
)

func main() {
	if err := run(); err != nil {
		log.Printf("web: %v", err)
		os.Exit(1)
	}
}

// run is the composition root: it loads configuration, builds the database
// pool, router, and HTTP server, and returns the first fatal error.
func run() error {
	cfg, err := config.Load("")
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	templates, err := newTemplateCache()
	if err != nil {
		return fmt.Errorf("load templates: %w", err)
	}

	ctx := context.Background()
	pool, err := openPool(ctx, cfg.DatabaseURL)
	if err != nil {
		return fmt.Errorf("connect database: %w", err)
	}
	defer pool.Close()

	var mail emailSender
	if cfg.SMTPHost == "" {
		mail = mailer.NewLog(cfg.SMTPFrom)
	} else {
		mail = mailer.NewSMTP(mailer.Config{
			Host:     cfg.SMTPHost,
			Port:     cfg.SMTPPort,
			From:     cfg.SMTPFrom,
			Username: cfg.SMTPUsername,
			Password: cfg.SMTPPassword,
		})
	}

	hub := newChatHub()
	defer hub.Close()

	app := &application{
		queries: database.New(pool),
		media: storage.NewS3(storage.Config{
			Endpoint:  cfg.S3Endpoint,
			Region:    cfg.S3Region,
			Bucket:    cfg.S3Bucket,
			AccessKey: cfg.S3AccessKey,
			SecretKey: cfg.S3SecretKey,
		}),
		mail:          mail,
		hub:           hub,
		templates:     templates,
		secureCookies: cfg.Env == "production",
	}

	srv := newServer(cfg.ServerAddr, app.routes())

	signalCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	errCh := make(chan error, 1)
	go func() {
		log.Printf("starting server on %s (env=%s)", cfg.ServerAddr, cfg.Env)
		errCh <- srv.ListenAndServe()
	}()

	select {
	case err := <-errCh:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("listen and serve: %w", err)
		}
		return nil
	case <-signalCtx.Done():
		// Restore default signal handling so a second signal kills the process
		// even if graceful shutdown is still draining requests.
		stop()
		log.Printf("shutting down server")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			_ = srv.Close()
			return fmt.Errorf("shutdown: %w", err)
		}
		log.Printf("server stopped")
		return nil
	}
}

// newServer builds the HTTP server with defensive timeouts.
func newServer(addr string, handler http.Handler) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: serverReadHeaderTimeout,
		ReadTimeout:       serverReadTimeout,
		WriteTimeout:      serverWriteTimeout,
		IdleTimeout:       serverIdleTimeout,
	}
}

// openPool creates a pgx connection pool and verifies the database is
// reachable before the server starts accepting traffic.
func openPool(ctx context.Context, dsn string) (*pgxpool.Pool, error) {
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return nil, fmt.Errorf("create pool: %w", err)
	}

	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := pool.Ping(pingCtx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping: %w", err)
	}
	return pool, nil
}
