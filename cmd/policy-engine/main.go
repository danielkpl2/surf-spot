// Command policy-engine runs the stateless policy decision service. The
// platform uses it when POLICY_ENGINE_URL is set; any number of replicas can
// run behind one Service because requests carry everything needed.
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
	"github.com/danielkpl2/surf-spot/internal/pdp"
)

func main() {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil)).With("service", "policy-engine")
	addr := os.Getenv("POLICY_ENGINE_ADDR")
	if addr == "" {
		addr = ":8082"
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	metrics := obs.NewRegistry()
	httpapi.RegisterMetrics(metrics)
	mux := http.NewServeMux()
	mux.Handle("GET /metrics", metrics.Handler())
	mux.Handle("/", pdp.Handler(log))
	srv := &http.Server{Addr: addr, Handler: httpapi.LogRequests(log, metrics, mux), ReadHeaderTimeout: 5 * time.Second}

	errCh := make(chan error, 1)
	go func() {
		log.Info("policy engine listening", "addr", addr)
		errCh <- srv.ListenAndServe()
	}()
	select {
	case err := <-errCh:
		log.Error("policy engine stopped", "err", err)
		os.Exit(1)
	case <-ctx.Done():
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Error("shutdown", "err", err)
	}
}
