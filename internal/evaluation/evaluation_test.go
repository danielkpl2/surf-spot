package evaluation

import (
	"reflect"
	"testing"

	"github.com/danielkpl2/surf-spot/internal/access"
	"github.com/danielkpl2/surf-spot/internal/identity"
	"github.com/danielkpl2/surf-spot/internal/policy"
)

var (
	grants = []access.Grant{
		{RoleID: "eng", ApplicationID: "portal", Entitlement: "developer"},
		{RoleID: "fin", ApplicationID: "portal", Entitlement: "finance"},
		{RoleID: "all", ApplicationID: "wiki", Entitlement: "reader"},
	}
	engPolicy = policy.Policy{ID: "p-eng", Enabled: true, Department: "Engineering", RoleID: "eng"}
	finPolicy = policy.Policy{ID: "p-fin", Enabled: true, Department: "Finance", RoleID: "fin"}
)

func person(id, dept string, status identity.Status) identity.Identity {
	return identity.Identity{ID: id, GivenName: id, FamilyName: "X", Department: dept, EmploymentStatus: status}
}

func TestBatchComparesDesiredWithRecords(t *testing.T) {
	idents := []identity.Identity{
		person("new", "Engineering", identity.StatusActive),      // no record → create
		person("synced", "Engineering", identity.StatusActive),   // matches record
		person("moved", "Finance", identity.StatusActive),        // record has developer → update
		person("left", "Engineering", identity.StatusTerminated), // active record → deactivate
		person("gone", "Engineering", identity.StatusTerminated), // inactive record → in sync
	}
	records := []Record{
		{IdentityID: "synced", ApplicationID: "portal", Active: true, Entitlements: []string{"developer"}},
		{IdentityID: "moved", ApplicationID: "portal", Active: true, Entitlements: []string{"developer"}},
		{IdentityID: "left", ApplicationID: "portal", Active: true, Entitlements: []string{"developer"}},
		{IdentityID: "gone", ApplicationID: "portal", Active: false, Entitlements: []string{"developer"}},
	}
	res := Batch(idents, []policy.Policy{engPolicy, finPolicy}, grants, nil, records)

	if res.Identities != 5 || res.InSync != 2 {
		t.Fatalf("identities=%d inSync=%d", res.Identities, res.InSync)
	}
	got := map[string]Action{}
	for _, e := range res.NeedsChange {
		if len(e.Pending) != 1 {
			t.Fatalf("%s: pending=%+v", e.IdentityID, e.Pending)
		}
		got[e.IdentityID] = e.Pending[0].Action
	}
	want := map[string]Action{"new": ActionCreate, "moved": ActionUpdate, "left": ActionDeactivate}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("actions = %v, want %v", got, want)
	}
}

func TestSimulateDisablingPolicy(t *testing.T) {
	idents := []identity.Identity{
		person("alice", "Engineering", identity.StatusActive),
		person("bob", "Finance", identity.StatusActive),
		person("carol", "Engineering", identity.StatusTerminated),
	}
	current := []policy.Policy{engPolicy, finPolicy}
	disabled := engPolicy
	disabled.Enabled = false

	sim := Simulate(idents, current, WithPolicy(current, disabled), grants, nil)

	if len(sim.Affected) != 1 || sim.Affected[0].IdentityID != "alice" || sim.Losses != 1 || sim.Gains != 0 {
		t.Fatalf("simulation = %+v", sim)
	}
	want := []AccessChange{{ApplicationID: "portal", Gained: []string{}, Lost: []string{"developer"}, AccessRemoved: true}}
	if got := sim.Affected[0].Changes; !reflect.DeepEqual(got, want) {
		t.Fatalf("changes = %+v, want %+v", got, want)
	}
}

func TestSimulateNewPolicyMergesWithExistingAccess(t *testing.T) {
	idents := []identity.Identity{person("alice", "Engineering", identity.StatusActive)}
	current := []policy.Policy{engPolicy}
	extra := policy.Policy{Enabled: true, Department: "Engineering", RoleID: "fin"}

	sim := Simulate(idents, current, WithPolicy(current, extra), grants, nil)

	want := []AccessChange{{ApplicationID: "portal", Gained: []string{"finance"}, Lost: []string{}}}
	if len(sim.Affected) != 1 || !reflect.DeepEqual(sim.Affected[0].Changes, want) {
		t.Fatalf("simulation = %+v", sim)
	}
	if sim.Affected[0].RolesAfter[0] != "eng" || len(sim.Affected[0].RolesAfter) != 2 {
		t.Fatalf("roles after = %v", sim.Affected[0].RolesAfter)
	}
}

func TestSimulateNoChange(t *testing.T) {
	idents := []identity.Identity{person("alice", "Engineering", identity.StatusActive)}
	current := []policy.Policy{engPolicy}
	if sim := Simulate(idents, current, WithPolicy(current, engPolicy), grants, nil); len(sim.Affected) != 0 {
		t.Fatalf("expected no impact, got %+v", sim)
	}
}

func TestSimulationAndBatchReportSoDViolations(t *testing.T) {
	idents := []identity.Identity{person("alice", "Engineering", identity.StatusActive)}
	rules := []access.SoDRule{{ID: "r1", Name: "dev vs fin", ApplicationID: "portal", EntitlementA: "developer", EntitlementB: "finance"}}
	current := []policy.Policy{engPolicy}
	proposed := WithPolicy(current, policy.Policy{Enabled: true, Department: "Engineering", RoleID: "fin"})

	sim := Simulate(idents, current, proposed, grants, rules)
	if sim.NewViolations != 1 || len(sim.Affected[0].NewViolations) != 1 || sim.Affected[0].NewViolations[0].RuleID != "r1" {
		t.Fatalf("simulation = %+v", sim)
	}
	res := Batch(idents, proposed, grants, rules, nil)
	if res.Violations != 1 || len(res.NeedsChange[0].Violations) != 1 {
		t.Fatalf("batch = %+v", res)
	}
}
