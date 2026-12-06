// Command platform runs the SurfSpot IGA platform API.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/danielkpl2/surf-spot/internal/access"
	"github.com/danielkpl2/surf-spot/internal/connector"
	"github.com/danielkpl2/surf-spot/internal/connector/scimconnector"
	"github.com/danielkpl2/surf-spot/internal/httpapi"
	"github.com/danielkpl2/surf-spot/internal/identity"
	"github.com/danielkpl2/surf-spot/internal/provisioning"
	"github.com/danielkpl2/surf-spot/internal/storage/sqlite"
	"github.com/danielkpl2/surf-spot/migrations"
	"github.com/danielkpl2/surf-spot/web"
)

func main() {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	if err := run(log); err != nil {
		log.Error("platform stopped", "err", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	addr := env("PLATFORM_ADDR", ":8080")
	dbPath := env("PLATFORM_DB", "data/platform.db")
	clientURL := env("CLIENT_BASE_URL", "http://localhost:8081/scim/v2")
	token := env("SCIM_TOKEN", "surfspot-demo-token")

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	db, err := sqlite.Open(ctx, dbPath, migrations.Platform())
	if err != nil {
		return err
	}
	defer db.Close()
	store := sqlite.NewStore(db)
	if err := store.Seed(ctx, clientURL); err != nil {
		return err
	}

	httpClient := &http.Client{Timeout: scimconnector.DefaultTimeout}
	connectFn := func(app access.Application) (connector.Connector, error) {
		if app.Type != "scim" {
			return nil, errors.New("unsupported application type " + app.Type)
		}
		return scimconnector.New(app.BaseURL, token, httpClient), nil
	}
	api := httpapi.New(store, identity.NewService(store), provisioning.NewService(store, connectFn), log)
	mux := http.NewServeMux()
	api.Routes(mux)
	mux.Handle("/", httpapi.SPA(web.Assets()))

	srv := &http.Server{Addr: addr, Handler: httpapi.LogRequests(log, mux), ReadHeaderTimeout: 5 * time.Second}
	return serve(ctx, log, srv, "platform", "db", dbPath)
}

func serve(ctx context.Context, log *slog.Logger, srv *http.Server, name string, attrs ...any) error {
	errCh := make(chan error, 1)
	go func() {
		log.Info(name+" listening", append([]any{"addr", srv.Addr}, attrs...)...)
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
