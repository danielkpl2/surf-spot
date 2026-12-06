package scimconnector_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/danielkpl2/surf-spot/internal/connector"
	"github.com/danielkpl2/surf-spot/internal/connector/scimconnector"
	"github.com/danielkpl2/surf-spot/internal/testenv"
)

func TestConnectorAgainstSimulatedClient(t *testing.T) {
	env := testenv.New(t)
	ctx := context.Background()
	c := env.SCIM

	if _, err := c.FindUserByExternalID(ctx, "idn_x"); !errors.Is(err, connector.ErrNotFound) {
		t.Fatalf("find before create: %v, want ErrNotFound", err)
	}
	created, err := c.CreateUser(ctx, connector.Account{
		ExternalID: "idn_x", UserName: "x@example.test", GivenName: "X", FamilyName: "Y",
		Email: "x@example.test", Title: "Engineer", Active: true, Entitlements: []string{"developer"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if created.TargetID == "" || !created.Active || created.Email != "x@example.test" || created.GivenName != "X" {
		t.Fatalf("created = %+v", created)
	}
	if _, err := c.CreateUser(ctx, connector.Account{ExternalID: "idn_x", UserName: "z@example.test"}); !errors.Is(err, connector.ErrConflict) {
		t.Fatalf("duplicate create: %v, want ErrConflict", err)
	}

	found, err := c.FindUserByExternalID(ctx, "idn_x")
	if err != nil || found.TargetID != created.TargetID {
		t.Fatalf("find: %+v %v", found, err)
	}

	inactive, ents := false, []string{"finance"}
	updated, err := c.UpdateUser(ctx, created.TargetID, connector.Changes{Active: &inactive, Entitlements: &ents})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Active || !slices.Equal(updated.Entitlements, ents) {
		t.Fatalf("updated = %+v", updated)
	}
	got, err := c.GetUser(ctx, created.TargetID)
	if err != nil || got.Active || got.Email != "x@example.test" {
		t.Fatalf("get after update: %+v %v", got, err)
	}
	if _, err := c.GetUser(ctx, "usr_missing"); !errors.Is(err, connector.ErrNotFound) {
		t.Fatalf("get missing: %v, want ErrNotFound", err)
	}
}

func TestConnectorSendsToken(t *testing.T) {
	env := testenv.New(t)
	bad := scimconnector.New(env.Client.URL+"/scim/v2", "wrong-token", env.Client.Client())
	_, err := bad.FindUserByExternalID(context.Background(), "idn_x")
	if err == nil || errors.Is(err, connector.ErrNotFound) {
		t.Fatalf("expected authorisation failure, got %v", err)
	}
}

func TestConnectorReportsTargetErrors(t *testing.T) {
	env := testenv.New(t)
	env.FailNext(t, 1, true)
	_, err := env.SCIM.FindUserByExternalID(context.Background(), "idn_x")
	if err == nil || errors.Is(err, connector.ErrNotFound) {
		t.Fatalf("expected target failure, got %v", err)
	}
}
