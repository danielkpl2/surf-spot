// Package testenv wires a complete platform against an in-process simulated
// client for integration tests: two separate temp SQLite databases, the real
// SCIM connector, and the simulated client served over httptest.
package testenv

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/danielkpl2/surf-spot/internal/access"
	"github.com/danielkpl2/surf-spot/internal/connector"
	"github.com/danielkpl2/surf-spot/internal/connector/scimconnector"
	"github.com/danielkpl2/surf-spot/internal/identity"
	"github.com/danielkpl2/surf-spot/internal/provisioning"
	"github.com/danielkpl2/surf-spot/internal/simclient"
	"github.com/danielkpl2/surf-spot/internal/storage/sqlite"
	"github.com/danielkpl2/surf-spot/migrations"
)

const Token = "test-token"

type Env struct {
	Store        *sqlite.Store
	Identities   *identity.Service
	Provisioning *provisioning.Service
	Client       *httptest.Server // simulated client
	SCIM         *scimconnector.Client
	Log          *slog.Logger
}

func New(t *testing.T) *Env {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))

	clientDB, err := sqlite.Open(ctx, filepath.Join(dir, "client.db"), migrations.Client())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { clientDB.Close() })
	// Listen first so the handler knows its own URL before serving starts.
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	baseURL := "http://" + l.Addr().String()
	client := &httptest.Server{
		Listener: l,
		Config:   &http.Server{Handler: simclient.New(clientDB, Token, baseURL+"/scim/v2", log).Handler()},
	}
	client.Start()
	t.Cleanup(client.Close)

	db, err := sqlite.Open(ctx, filepath.Join(dir, "platform.db"), migrations.Platform())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	store := sqlite.NewStore(db)
	if err := store.Seed(ctx, client.URL+"/scim/v2", ""); err != nil {
		t.Fatal(err)
	}

	scim := scimconnector.New(client.URL+"/scim/v2", Token, client.Client())
	connectFn := func(app access.Application) (connector.Connector, error) {
		return scimconnector.New(app.BaseURL, Token, client.Client()), nil
	}
	return &Env{
		Store:        store,
		Identities:   identity.NewService(store),
		Provisioning: provisioning.NewService(store, connectFn),
		Client:       client,
		SCIM:         scim,
		Log:          log,
	}
}

// FailNext makes the simulated client fail its next n SCIM writes (and reads
// too if includeReads).
func (e *Env) FailNext(t *testing.T, n int, includeReads bool) {
	t.Helper()
	body := strings.NewReader(`{"count":` + strconv.Itoa(n) + `,"status":503,"includeReads":` + strconv.FormatBool(includeReads) + `}`)
	resp, err := e.Client.Client().Post(e.Client.URL+"/admin/fail-next", "application/json", body)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("fail-next: status %d", resp.StatusCode)
	}
}
