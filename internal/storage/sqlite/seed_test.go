package sqlite_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/danielkpl2/surf-spot/internal/storage/sqlite"
	"github.com/danielkpl2/surf-spot/migrations"
)

func TestSeedIsIdempotentAndKeepsEdits(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "platform.db")
	db, err := sqlite.Open(ctx, path, migrations.Platform())
	if err != nil {
		t.Fatal(err)
	}
	store := sqlite.NewStore(db)
	if err := store.Seed(ctx, "http://localhost:8081/scim/v2", ""); err != nil {
		t.Fatal(err)
	}
	alice, _ := store.GetIdentity(ctx, sqlite.SeedAliceID)
	alice.Department = "Finance"
	if _, err := store.UpdateIdentity(ctx, alice); err != nil {
		t.Fatal(err)
	}
	db.Close()

	// Reopen (migrations already applied) and seed again.
	db, err = sqlite.Open(ctx, path, migrations.Platform())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	store = sqlite.NewStore(db)
	if err := store.Seed(ctx, "http://localhost:8081/scim/v2", ""); err != nil {
		t.Fatal(err)
	}
	ids, _ := store.ListIdentities(ctx)
	pols, _ := store.ListPolicies(ctx)
	apps, _ := store.ListApplications(ctx)
	grants, _ := store.ListGrants(ctx)
	if len(ids) != 2 || len(pols) != 3 || len(apps) != 1 || len(grants) != 3 {
		t.Fatalf("counts after reseed: ids=%d policies=%d apps=%d grants=%d", len(ids), len(pols), len(apps), len(grants))
	}
	if a, _ := store.GetIdentity(ctx, sqlite.SeedAliceID); a.Department != "Finance" {
		t.Fatalf("seed overwrote edit: %+v", a)
	}
}
