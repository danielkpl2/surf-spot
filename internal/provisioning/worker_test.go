package provisioning_test

import (
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/danielkpl2/surf-spot/internal/identity"
	"github.com/danielkpl2/surf-spot/internal/policy"
	"github.com/danielkpl2/surf-spot/internal/provisioning"
	"github.com/danielkpl2/surf-spot/internal/storage/sqlite"
	"github.com/danielkpl2/surf-spot/internal/testenv"
)

func newWorker(env *testenv.Env) *provisioning.Worker {
	w := provisioning.NewWorker(env.Provisioning, env.Store, slog.New(slog.NewTextHandler(io.Discard, nil)))
	w.BaseBackoff, w.MaxBackoff = 10*time.Millisecond, 40*time.Millisecond
	return w
}

func events(t *testing.T, env *testenv.Env) []provisioning.Event {
	t.Helper()
	evs, err := env.Store.ListEvents(ctx, "", 100)
	if err != nil {
		t.Fatal(err)
	}
	return evs // newest first
}

func process(t *testing.T, w *provisioning.Worker) int {
	t.Helper()
	n, err := w.ProcessDue(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestIdentityChangeIsProvisionedByWorker(t *testing.T) {
	env := testenv.New(t)
	w := newWorker(env)
	update(t, env, func(in *identity.Input) { in.JobTitle = "Staff Engineer" })

	evs := events(t, env)
	if len(evs) != 1 || evs[0].Type != provisioning.EventIdentityChanged || evs[0].IdentityID != alice || evs[0].Status != "pending" {
		t.Fatalf("outbox = %+v", evs)
	}
	if n := process(t, w); n != 1 {
		t.Fatalf("claimed %d events, want 1", n)
	}
	if acct := target(t, env); !acct.Active || acct.Title != "Staff Engineer" {
		t.Fatalf("account = %+v", acct)
	}
	if evs := events(t, env); evs[0].Status != "done" || evs[0].Attempts != 1 {
		t.Fatalf("event after processing = %+v", evs[0])
	}
	if n := process(t, w); n != 0 {
		t.Fatalf("done events re-claimed: %d", n)
	}
}

func TestWorkerRetriesWithBackoff(t *testing.T) {
	env := testenv.New(t)
	w := newWorker(env)
	update(t, env, func(in *identity.Input) { in.JobTitle = "Staff Engineer" })
	env.FailNext(t, 1, false)

	process(t, w)
	ev := events(t, env)[0]
	if ev.Status != "pending" || ev.Attempts != 1 || ev.LastError == "" || !ev.NextAttemptAt.After(time.Now()) {
		t.Fatalf("after failure: %+v", ev)
	}
	if n := process(t, w); n != 0 {
		t.Fatal("event retried before its backoff elapsed")
	}
	time.Sleep(30 * time.Millisecond)
	process(t, w)
	if ev := events(t, env)[0]; ev.Status != "done" || ev.Attempts != 2 {
		t.Fatalf("after retry: %+v", ev)
	}
	if !target(t, env).Active {
		t.Fatal("account not created by retried event")
	}
}

func TestWorkerDeadLettersAfterMaxAttempts(t *testing.T) {
	env := testenv.New(t)
	w := newWorker(env)
	w.MaxAttempts = 2
	update(t, env, func(in *identity.Input) { in.JobTitle = "Staff Engineer" })
	env.FailNext(t, 20, false)

	process(t, w)
	time.Sleep(30 * time.Millisecond)
	process(t, w)
	if ev := events(t, env)[0]; ev.Status != "dead" || ev.Attempts != 2 {
		t.Fatalf("expected dead-lettered event, got %+v", ev)
	}
	time.Sleep(50 * time.Millisecond)
	if n := process(t, w); n != 0 {
		t.Fatal("dead event was claimed again")
	}
}

func TestWorkerCoalescesEventsForSameIdentity(t *testing.T) {
	env := testenv.New(t)
	w := newWorker(env)
	update(t, env, func(in *identity.Input) { in.JobTitle = "One" })
	update(t, env, func(in *identity.Input) { in.JobTitle = "Two" })

	if n := process(t, w); n != 2 {
		t.Fatalf("claimed %d, want 2", n)
	}
	ops, _ := env.Store.ListOperations(ctx, provisioning.OperationQuery{IdentityID: alice})
	if len(ops) != 1 || ops[0].Operation != provisioning.OpCreate {
		t.Fatalf("expected one reconciliation for both events, got %+v", ops)
	}
	if acct := target(t, env); acct.Title != "Two" {
		t.Fatalf("account title = %q, want latest", acct.Title)
	}
	for _, ev := range events(t, env) {
		if ev.Status != "done" {
			t.Fatalf("event not completed: %+v", ev)
		}
	}
}

func TestCatalogChangeReconcilesEveryone(t *testing.T) {
	env := testenv.New(t)
	w := newWorker(env)
	if _, err := env.Store.CreatePolicy(ctx, policy.Policy{Name: "Everyone reads", Enabled: true, Kind: identity.KindHuman, RoleID: sqlite.SeedRoleAgent}); err != nil {
		t.Fatal(err)
	}
	if evs := events(t, env); len(evs) != 1 || evs[0].Type != provisioning.EventCatalogChanged {
		t.Fatalf("outbox = %+v", evs)
	}
	process(t, w)
	if acct := target(t, env); len(acct.Entitlements) != 2 {
		t.Fatalf("alice entitlements = %v, want developer + read-only", acct.Entitlements)
	}
	if _, err := env.SCIM.FindUserByExternalID(ctx, sqlite.SeedAgentID); err != nil {
		t.Fatalf("agent not provisioned by catalog event: %v", err)
	}
}
