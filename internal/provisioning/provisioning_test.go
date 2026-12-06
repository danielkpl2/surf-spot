package provisioning_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/danielkpl2/surf-spot/internal/apperr"
	"github.com/danielkpl2/surf-spot/internal/connector"
	"github.com/danielkpl2/surf-spot/internal/identity"
	"github.com/danielkpl2/surf-spot/internal/policy"
	"github.com/danielkpl2/surf-spot/internal/provisioning"
	"github.com/danielkpl2/surf-spot/internal/storage/sqlite"
	"github.com/danielkpl2/surf-spot/internal/testenv"
)

const alice = sqlite.SeedAliceID

var ctx = context.Background()

func provision(t *testing.T, env *testenv.Env) provisioning.Operation {
	t.Helper()
	res, err := env.Provisioning.Provision(ctx, "test", alice)
	if err != nil {
		t.Fatal(err)
	}
	// Provisioning Alice also reconciles the agent she owns; return Alice's own operation.
	var own []provisioning.Operation
	for _, op := range res.Operations {
		if op.IdentityID == alice {
			own = append(own, op)
		}
	}
	if len(own) != 1 {
		t.Fatalf("got %d operations for alice, want 1: %+v", len(own), res.Operations)
	}
	return own[0]
}

func target(t *testing.T, env *testenv.Env) connector.Account {
	t.Helper()
	a, err := env.SCIM.FindUserByExternalID(ctx, alice)
	if err != nil {
		t.Fatalf("target account: %v", err)
	}
	return a
}

func update(t *testing.T, env *testenv.Env, change func(*identity.Input)) {
	t.Helper()
	cur, err := env.Identities.Get(ctx, alice)
	if err != nil {
		t.Fatal(err)
	}
	in := identity.Input{
		UserName: cur.UserName, GivenName: cur.GivenName, FamilyName: cur.FamilyName, Email: cur.Email,
		Department: cur.Department, JobTitle: cur.JobTitle, EmploymentStatus: cur.EmploymentStatus,
	}
	change(&in)
	if _, err := env.Identities.Update(ctx, "test", alice, in); err != nil {
		t.Fatal(err)
	}
}

func assertOp(t *testing.T, op provisioning.Operation, typ provisioning.OpType, status provisioning.Status) {
	t.Helper()
	if op.Operation != typ || op.Status != status {
		t.Fatalf("operation = %s/%s (%s), want %s/%s", op.Operation, op.Status, op.ErrorMessage, typ, status)
	}
}

func TestJoinerMoverLeaver(t *testing.T) {
	env := testenv.New(t)

	// Scenario A: joiner gets an account with the developer entitlement.
	op := provision(t, env)
	assertOp(t, op, provisioning.OpCreate, provisioning.StatusSucceeded)
	acct := target(t, env)
	if !acct.Active || !slices.Equal(acct.Entitlements, []string{"developer"}) || acct.UserName != "alice@example.test" {
		t.Fatalf("after join: %+v", acct)
	}

	// Re-provisioning is a no-op and creates no duplicate.
	assertOp(t, provision(t, env), provisioning.OpNoop, provisioning.StatusSucceeded)
	if again := target(t, env); again.TargetID != acct.TargetID {
		t.Fatalf("account replaced: %s vs %s", again.TargetID, acct.TargetID)
	}

	// Scenario B: mover swaps entitlements on the same account.
	update(t, env, func(in *identity.Input) { in.Department = "Finance" })
	assertOp(t, provision(t, env), provisioning.OpUpdate, provisioning.StatusSucceeded)
	moved := target(t, env)
	if moved.TargetID != acct.TargetID || !moved.Active || !slices.Equal(moved.Entitlements, []string{"finance"}) {
		t.Fatalf("after move: %+v", moved)
	}

	// Scenario C: leaver is deactivated; entitlements are left unchanged.
	update(t, env, func(in *identity.Input) { in.EmploymentStatus = identity.StatusTerminated })
	assertOp(t, provision(t, env), provisioning.OpDeactivate, provisioning.StatusSucceeded)
	left := target(t, env)
	if left.Active || !slices.Equal(left.Entitlements, []string{"finance"}) {
		t.Fatalf("after leave: %+v", left)
	}
	assertOp(t, provision(t, env), provisioning.OpNoop, provisioning.StatusSucceeded)

	// Rehire reactivates the same account with the newly desired entitlements.
	update(t, env, func(in *identity.Input) {
		in.EmploymentStatus, in.Department = identity.StatusActive, "Engineering"
	})
	assertOp(t, provision(t, env), provisioning.OpUpdate, provisioning.StatusSucceeded)
	if back := target(t, env); back.TargetID != acct.TargetID || !back.Active || !slices.Equal(back.Entitlements, []string{"developer"}) {
		t.Fatalf("after rehire: %+v", back)
	}

	// The platform's record mirrors the target.
	accts, err := env.Store.ListAccounts(ctx, alice)
	if err != nil || len(accts) != 1 || accts[0].TargetAccountID != acct.TargetID || !accts[0].Active {
		t.Fatalf("records = %+v, %v", accts, err)
	}
}

func TestAdoptsExistingTargetAccountByExternalID(t *testing.T) {
	env := testenv.New(t)
	existing, err := env.SCIM.CreateUser(ctx, connector.Account{ExternalID: alice, UserName: "alice@example.test", Active: false})
	if err != nil {
		t.Fatal(err)
	}
	assertOp(t, provision(t, env), provisioning.OpUpdate, provisioning.StatusSucceeded)
	got := target(t, env)
	if got.TargetID != existing.TargetID || !got.Active || !slices.Equal(got.Entitlements, []string{"developer"}) {
		t.Fatalf("adopted account = %+v", got)
	}
}

func TestDetectsDriftInTarget(t *testing.T) {
	env := testenv.New(t)
	provision(t, env)
	acct := target(t, env)
	off := false
	if _, err := env.SCIM.UpdateUser(ctx, acct.TargetID, connector.Changes{Active: &off}); err != nil {
		t.Fatal(err)
	}
	assertOp(t, provision(t, env), provisioning.OpUpdate, provisioning.StatusSucceeded)
	if !target(t, env).Active {
		t.Fatal("drift not corrected")
	}
}

func TestFailureIsRecordedAndRetrySucceeds(t *testing.T) {
	env := testenv.New(t)
	env.FailNext(t, 1, false)
	failed := provision(t, env)
	if failed.Status != provisioning.StatusFailed || failed.ErrorMessage == "" {
		t.Fatalf("expected failed operation, got %+v", failed)
	}
	if _, err := env.SCIM.FindUserByExternalID(ctx, alice); !errors.Is(err, connector.ErrNotFound) {
		t.Fatalf("account should not exist yet: %v", err)
	}
	if id, _ := env.Identities.Get(ctx, alice); id.EmploymentStatus != identity.StatusActive {
		t.Fatal("identity changed by failure")
	}
	stored, _ := env.Store.GetOperation(ctx, failed.ID)
	assertOp(t, stored, provisioning.OpCreate, provisioning.StatusFailed)

	retried, err := env.Provisioning.Retry(ctx, "test", failed.ID)
	if err != nil {
		t.Fatal(err)
	}
	assertOp(t, retried, provisioning.OpCreate, provisioning.StatusSucceeded)
	if retried.RetryOf != failed.ID || retried.AttemptCount != 2 {
		t.Fatalf("retry metadata = %+v", retried)
	}
	if !target(t, env).Active {
		t.Fatal("account not created by retry")
	}
	stored, _ = env.Store.GetOperation(ctx, failed.ID)
	if stored.Status != provisioning.StatusSuperseded {
		t.Fatalf("original status = %s, want superseded", stored.Status)
	}
	if _, err := env.Provisioning.Retry(ctx, "test", failed.ID); !errors.Is(err, apperr.ErrConflict) {
		t.Fatalf("second retry of same op: %v, want ErrConflict", err)
	}
	events, _ := env.Store.ListAudit(ctx, auditQuery(alice))
	if !hasAction(events, "provisioning.failed") || !hasAction(events, "provisioning.succeeded") {
		t.Fatalf("audit events missing: %+v", events)
	}
}

func TestLookupFailureIsRecordedAsReconcile(t *testing.T) {
	env := testenv.New(t)
	env.FailNext(t, 1, true)
	failed := provision(t, env)
	assertOp(t, failed, provisioning.OpReconcile, provisioning.StatusFailed)
	retried, err := env.Provisioning.Retry(ctx, "test", failed.ID)
	if err != nil {
		t.Fatal(err)
	}
	assertOp(t, retried, provisioning.OpCreate, provisioning.StatusSucceeded)
}

func TestRetryUsesCurrentStateNotStaleRequest(t *testing.T) {
	env := testenv.New(t)
	provision(t, env)

	// Termination fails at the target...
	update(t, env, func(in *identity.Input) { in.EmploymentStatus = identity.StatusTerminated })
	env.FailNext(t, 1, false)
	failed := provision(t, env)
	if failed.Status != provisioning.StatusFailed {
		t.Fatalf("expected failure, got %+v", failed)
	}
	// ...then Alice is rehired into Finance before the operator retries.
	update(t, env, func(in *identity.Input) {
		in.EmploymentStatus, in.Department = identity.StatusActive, "Finance"
	})
	retried, err := env.Provisioning.Retry(ctx, "test", failed.ID)
	if err != nil {
		t.Fatal(err)
	}
	assertOp(t, retried, provisioning.OpUpdate, provisioning.StatusSucceeded)
	if got := target(t, env); !got.Active || !slices.Equal(got.Entitlements, []string{"finance"}) {
		t.Fatalf("retry applied stale state: %+v", got)
	}
}

func TestSuccessSupersedesEarlierFailures(t *testing.T) {
	env := testenv.New(t)
	env.FailNext(t, 1, false)
	failed := provision(t, env)
	assertOp(t, provision(t, env), provisioning.OpCreate, provisioning.StatusSucceeded)
	if stored, _ := env.Store.GetOperation(ctx, failed.ID); stored.Status != provisioning.StatusSuperseded {
		t.Fatalf("earlier failure status = %s, want superseded", stored.Status)
	}
}

func TestAccessViewComparesDesiredAndActual(t *testing.T) {
	env := testenv.New(t)
	view, err := env.Provisioning.Access(ctx, alice)
	if err != nil {
		t.Fatal(err)
	}
	if len(view.Applications) != 1 {
		t.Fatalf("applications = %+v", view.Applications)
	}
	app := view.Applications[0]
	if app.Desired == nil || app.Actual != nil || app.InSync || app.PendingAction != provisioning.OpCreate {
		t.Fatalf("before provisioning: %+v", app)
	}
	provision(t, env)
	view, _ = env.Provisioning.Access(ctx, alice)
	if app := view.Applications[0]; app.Actual == nil || !app.InSync {
		t.Fatalf("after provisioning: %+v", app)
	}
}

func TestSoDViolationBlocksProvisioning(t *testing.T) {
	env := testenv.New(t)
	assertOp(t, provision(t, env), provisioning.OpCreate, provisioning.StatusSucceeded)

	// A second policy would give Engineering staff the finance role too:
	// developer + finance breaks the seeded SoD rule.
	if _, err := env.Store.CreatePolicy(ctx, policy.Policy{Name: "Engineers get finance", Enabled: true, Department: "Engineering", RoleID: sqlite.SeedRoleFinance}); err != nil {
		t.Fatal(err)
	}
	blocked := provision(t, env)
	if blocked.Status != provisioning.StatusBlocked || blocked.ErrorMessage == "" {
		t.Fatalf("expected blocked operation, got %+v", blocked)
	}
	if got := target(t, env); !slices.Equal(got.Entitlements, []string{"developer"}) {
		t.Fatalf("target changed despite SoD block: %+v", got)
	}
	view, err := env.Provisioning.Access(ctx, alice)
	if err != nil || len(view.Applications[0].Violations) != 1 {
		t.Fatalf("access view violations: %+v %v", view.Applications, err)
	}
	events, _ := env.Store.ListAudit(ctx, auditQuery(alice))
	if !hasAction(events, "provisioning.blocked") {
		t.Fatal("blocked operation not audited")
	}
}

func TestAgentAccessFollowsOwner(t *testing.T) {
	env := testenv.New(t)
	agent := sqlite.SeedAgentID
	provision(t, env) // cascades to Alice's agent

	acct, err := env.SCIM.FindUserByExternalID(ctx, agent)
	if err != nil || !acct.Active || !slices.Equal(acct.Entitlements, []string{"read-only"}) {
		t.Fatalf("agent account = %+v, %v (agents only match the agent policy)", acct, err)
	}

	// Terminating the owner removes the agent's access in the same run.
	update(t, env, func(in *identity.Input) { in.EmploymentStatus = identity.StatusTerminated })
	res, err := env.Provisioning.Provision(ctx, "test", alice)
	if err != nil {
		t.Fatal(err)
	}
	var agentOp *provisioning.Operation
	for i := range res.Operations {
		if res.Operations[i].IdentityID == agent {
			agentOp = &res.Operations[i]
		}
	}
	if agentOp == nil {
		t.Fatalf("owner provisioning did not cascade: %+v", res.Operations)
	}
	assertOp(t, *agentOp, provisioning.OpDeactivate, provisioning.StatusSucceeded)
	if acct, _ := env.SCIM.FindUserByExternalID(ctx, agent); acct.Active {
		t.Fatal("agent still active after owner termination")
	}
	if a, _ := env.Identities.Get(ctx, agent); a.EmploymentStatus != identity.StatusActive {
		t.Fatal("agent's own status should be unchanged; only its effective access changes")
	}
}

func TestNonHumanIdentityValidation(t *testing.T) {
	env := testenv.New(t)
	base := identity.Input{GivenName: "Bot", FamilyName: "One", Email: "bot@agents.example.test", Kind: identity.KindAgent}
	cases := map[string]string{"": "ownerId", "idn_missing": "ownerId", sqlite.SeedAgentID: "ownerId"}
	for owner, field := range cases {
		in := base
		in.OwnerID = owner
		_, err := env.Identities.Create(ctx, "test", in)
		var v apperr.Validation
		if !errors.As(err, &v) || v[field] == "" {
			t.Fatalf("owner %q: err = %v, want validation on %s", owner, err, field)
		}
	}
	in := base
	in.OwnerID = alice
	if _, err := env.Identities.Create(ctx, "test", in); err != nil {
		t.Fatalf("valid agent rejected: %v", err)
	}
	human := identity.Input{GivenName: "H", FamilyName: "U", Email: "h@example.test", OwnerID: alice}
	if _, err := env.Identities.Create(ctx, "test", human); err == nil {
		t.Fatal("human with owner accepted")
	}
}
