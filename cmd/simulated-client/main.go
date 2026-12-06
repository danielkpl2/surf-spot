// Command simulated-client runs the simulated SCIM target application
// ("Company Portal") as a separate process with its own database.
package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/danielkpl2/surf-spot/internal/httpapi"
	"github.com/danielkpl2/surf-spot/internal/obs"
	"github.com/danielkpl2/surf-spot/internal/simclient"
	"github.com/danielkpl2/surf-spot/internal/storage/sqlite"
	"github.com/danielkpl2/surf-spot/migrations"
)

func main() {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil)).With("service", "simulated-client")
	if err := run(log); err != nil {
		log.Error("simulated client stopped", "err", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	addr := env("CLIENT_ADDR", ":8081")
	dbPath := env("CLIENT_DB", "data/client.db")
	publicURL := env("CLIENT_BASE_URL", "http://localhost:8081/scim/v2")
	token := env("SCIM_TOKEN", "surfspot-demo-token")

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	db, err := sqlite.Open(ctx, dbPath, migrations.Client())
	if err != nil {
		return err
	}
	defer db.Close()

	metrics := obs.NewRegistry()
	httpapi.RegisterMetrics(metrics)
	mux := http.NewServeMux()
	mux.Handle("GET /metrics", metrics.Handler())
	mux.Handle("/", simclient.New(db, token, publicURL, log).Handler())
	srv := &http.Server{
		Addr:              addr,
		Handler:           httpapi.LogRequests(log, metrics, mux),
		ReadHeaderTimeout: 5 * time.Second,
	}
	errCh := make(chan error, 1)
	go func() {
		log.Info("simulated client listening", "addr", addr, "db", dbPath)
		errCh <- srv.ListenAndServe()
	}()
	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
	}
	log.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return srv.Shutdown(shutdownCtx)
}

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
