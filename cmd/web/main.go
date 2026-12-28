// Command web starts the ShowYourWork HTTP server.
package main

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"

	"github.com/ajitstha42/go-showyourwork/internal/config"
)

func main() {
	if err := run(); err != nil {
		log.Printf("web: %v", err)
		os.Exit(1)
	}
}

// run is the composition root: it loads configuration, builds the router,
// starts the HTTP server, and returns the first fatal error.
func run() error {
	cfg, err := config.Load("")
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	srv := &http.Server{
		Addr:    cfg.ServerAddr,
		Handler: newRouter(),
	}

	log.Printf("starting server on %s (env=%s)", cfg.ServerAddr, cfg.Env)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("listen and serve: %w", err)
	}
	return nil
}
