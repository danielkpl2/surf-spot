// Command platform runs the SurfSpot IGA platform API.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/pprof"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/danielkpl2/surf-spot/internal/access"
	"github.com/danielkpl2/surf-spot/internal/connector"
	"github.com/danielkpl2/surf-spot/internal/connector/scimconnector"
	"github.com/danielkpl2/surf-spot/internal/httpapi"
	"github.com/danielkpl2/surf-spot/internal/identity"
	"github.com/danielkpl2/surf-spot/internal/obs"
	"github.com/danielkpl2/surf-spot/internal/pdp"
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
	consoleURL := os.Getenv("CLIENT_CONSOLE_URL") // browser URL of the client's page, if not the SCIM origin

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	db, err := sqlite.Open(ctx, dbPath, migrations.Platform())
	if err != nil {
		return err
	}
	defer db.Close()
	store := sqlite.NewStore(db)
	if err := store.Seed(ctx, clientURL, consoleURL); err != nil {
		return err
	}

	metrics := obs.NewRegistry()
	httpapi.RegisterMetrics(metrics)
	scimconnector.RegisterMetrics(metrics)
	provisioning.RegisterMetrics(metrics)
	metrics.GaugeFunc("surfspot_outbox_events", "Outbox events by status.", func() map[string]float64 {
		counts, err := store.EventCounts(context.Background())
		out := map[string]float64{}
		if err != nil {
			return out
		}
		for status, n := range counts {
			out[obs.Key(status)] = float64(n)
		}
		return out
	}, "status")

	httpClient := &http.Client{Timeout: scimconnector.DefaultTimeout}
	connectFn := func(app access.Application) (connector.Connector, error) {
		if app.Type != "scim" {
			return nil, errors.New("unsupported application type " + app.Type)
		}
		return scimconnector.New(app.BaseURL, token, httpClient).WithMetrics(metrics), nil
	}
	prov := provisioning.NewService(store, connectFn)
	prov.Metrics = metrics
	if url := os.Getenv("POLICY_ENGINE_URL"); url != "" {
		// Policy decisions come from the separate policy-engine service.
		prov.Decider = pdp.NewClient(url, nil)
		log.Info("using remote policy engine", "url", url)
	}
	api := httpapi.New(store, identity.NewService(store), prov, log)
	mux := http.NewServeMux()
	api.Routes(mux)
	mux.Handle("GET /metrics", metrics.Handler())
	mux.Handle("/", httpapi.SPA(web.Assets()))

	if debugAddr := os.Getenv("PLATFORM_DEBUG_ADDR"); debugAddr != "" {
		go serveDebug(log, debugAddr)
	}

	// AUTO_PROVISION=true runs the outbox worker: identity and policy changes
	// are provisioned automatically (with retries) instead of only on demand.
	var workerDone chan struct{}
	if api.AutoProvision = os.Getenv("AUTO_PROVISION") == "true"; api.AutoProvision {
		workerDone = make(chan struct{})
		go func() {
			defer close(workerDone)
			if err := provisioning.NewWorker(prov, store, log).Run(ctx); err != nil {
				log.Error("provisioning worker failed", "err", err)
			}
		}()
	}

	srv := &http.Server{Addr: addr, Handler: httpapi.LogRequests(log, metrics, mux), ReadHeaderTimeout: 5 * time.Second}
	err = serve(ctx, log, srv, "platform", "db", dbPath, "autoProvision", api.AutoProvision)
	if workerDone != nil {
		stop() // stop the worker even if the server failed
		<-workerDone
	}
	return err
}

// serveDebug exposes net/http/pprof on its own listener (e.g.
// 127.0.0.1:6060), never on the public API port.
func serveDebug(log *slog.Logger, addr string) {
	mux := http.NewServeMux()
	mux.HandleFunc("/debug/pprof/", pprof.Index)
	mux.HandleFunc("/debug/pprof/cmdline", pprof.Cmdline)
	mux.HandleFunc("/debug/pprof/profile", pprof.Profile)
	mux.HandleFunc("/debug/pprof/symbol", pprof.Symbol)
	mux.HandleFunc("/debug/pprof/trace", pprof.Trace)
	log.Info("pprof debug server listening", "addr", addr)
	srv := &http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	if err := srv.ListenAndServe(); err != nil {
		log.Error("debug server stopped", "err", err)
	}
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
