package pdp_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http/httptest"
	"reflect"
	"slices"
	"testing"

	"github.com/danielkpl2/surf-spot/internal/access"
	"github.com/danielkpl2/surf-spot/internal/apperr"
	"github.com/danielkpl2/surf-spot/internal/identity"
	"github.com/danielkpl2/surf-spot/internal/pdp"
	"github.com/danielkpl2/surf-spot/internal/policy"
	"github.com/danielkpl2/surf-spot/internal/storage/sqlite"
	"github.com/danielkpl2/surf-spot/internal/testenv"
)

func newServer(t *testing.T) *httptest.Server {
	srv := httptest.NewServer(pdp.Handler(slog.New(slog.NewTextHandler(io.Discard, nil))))
	t.Cleanup(srv.Close)
	return srv
}

func TestRemoteDecisionsMatchLocal(t *testing.T) {
	srv := newServer(t)
	cat := access.Catalog{
		Policies: []policy.Policy{{ID: "p", Enabled: true, Department: "Engineering", RoleID: "eng"}},
		Grants:   []access.Grant{{RoleID: "eng", ApplicationID: "portal", Entitlement: "developer"}},
		Rules:    []access.SoDRule{{ID: "r", Name: "x", ApplicationID: "portal", EntitlementA: "developer", EntitlementB: "finance"}},
	}
	idents := []identity.Identity{
		{ID: "a", Department: "Engineering", EmploymentStatus: identity.StatusActive},
		{ID: "b", Department: "Finance", EmploymentStatus: identity.StatusActive},
	}
	got, err := pdp.NewClient(srv.URL, srv.Client()).Decide(context.Background(), cat, idents)
	if err != nil {
		t.Fatal(err)
	}
	if want := access.Decide(cat, idents); !reflect.DeepEqual(got, want) {
		t.Fatalf("remote %+v\nlocal %+v", got, want)
	}
}

func TestProvisioningThroughRemoteEngine(t *testing.T) {
	env := testenv.New(t)
	srv := newServer(t)
	env.Provisioning.Decider = pdp.NewClient(srv.URL, srv.Client())
	ctx := context.Background()

	res, err := env.Provisioning.Provision(ctx, "test", sqlite.SeedAliceID)
	if err != nil || len(res.Operations) == 0 || res.Operations[0].Status != "succeeded" {
		t.Fatalf("provision via remote engine: %+v %v", res, err)
	}
	acct, err := env.SCIM.FindUserByExternalID(ctx, sqlite.SeedAliceID)
	if err != nil || !slices.Equal(acct.Entitlements, []string{"developer"}) {
		t.Fatalf("account = %+v %v", acct, err)
	}
	if batch, err := env.Provisioning.ProvisionAll(ctx, "test"); err != nil || batch.Identities != 2 {
		t.Fatalf("provision all via remote engine: %+v %v", batch, err)
	}

	srv.Close() // engine down: fail clearly, change nothing
	_, err = env.Provisioning.Provision(ctx, "test", sqlite.SeedAliceID)
	if !errors.Is(err, apperr.ErrUnavailable) {
		t.Fatalf("expected ErrUnavailable, got %v", err)
	}
}
