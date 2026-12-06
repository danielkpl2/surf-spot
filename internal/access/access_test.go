package access

import (
	"reflect"
	"slices"
	"sort"
	"testing"

	"github.com/danielkpl2/surf-spot/internal/identity"
	"github.com/danielkpl2/surf-spot/internal/policy"
)

func TestCalculateMergesEntitlementsPerApplication(t *testing.T) {
	policies := []policy.Policy{
		{Enabled: true, Department: "Engineering", RoleID: "engineering"},
		{Enabled: true, RoleID: "staff"},
	}
	grants := []Grant{
		{RoleID: "engineering", ApplicationID: "portal", Entitlement: "developer"},
		{RoleID: "engineering", ApplicationID: "portal", Entitlement: "viewer"},
		{RoleID: "staff", ApplicationID: "portal", Entitlement: "viewer"},
		{RoleID: "staff", ApplicationID: "wiki", Entitlement: "reader"},
		{RoleID: "finance", ApplicationID: "portal", Entitlement: "finance"},
	}
	id := identity.Identity{Department: "Engineering", EmploymentStatus: identity.StatusActive}

	roles, desired := Calculate(id, policies, grants)

	if want := []string{"engineering", "staff"}; !reflect.DeepEqual(roles, want) {
		t.Fatalf("roles = %v, want %v", roles, want)
	}
	want := map[string]Desired{
		"portal": {ApplicationID: "portal", Roles: []string{"engineering", "staff"}, Entitlements: []string{"developer", "viewer"}},
		"wiki":   {ApplicationID: "wiki", Roles: []string{"staff"}, Entitlements: []string{"reader"}},
	}
	if !reflect.DeepEqual(desired, want) {
		t.Fatalf("desired = %+v, want %+v", desired, want)
	}
}

// The engine's index must never change results: compare with a brute-force
// evaluation of every policy over many attribute combinations.
func TestEngineMatchesBruteForce(t *testing.T) {
	depts := []string{"Engineering", "engineering ", "ENGINEERING", "Finance", "Sales", "", " "}
	statuses := []identity.Status{identity.StatusActive, identity.StatusInactive, identity.StatusTerminated}
	var policies []policy.Policy
	for i, d := range depts {
		for j, s := range append([]identity.Status{""}, statuses...) {
			policies = append(policies, policy.Policy{
				Enabled: (i+j)%4 != 0, Department: d, EmploymentStatus: s, RoleID: string(rune('a' + (i*5+j)%9)),
			})
		}
	}
	var grants []Grant
	for r := 'a'; r <= 'i'; r++ {
		grants = append(grants,
			Grant{RoleID: string(r), ApplicationID: "app" + string('0'+r%3), Entitlement: "e" + string(r)},
			Grant{RoleID: string(r), ApplicationID: "app0", Entitlement: "shared"},
		)
	}
	engine := NewEngine(policies, grants)
	for _, d := range depts {
		for _, s := range statuses {
			id := identity.Identity{Department: d, EmploymentStatus: s}
			gotRoles, gotDesired := engine.Calculate(id)
			wantRoles, wantDesired := bruteForce(id, policies, grants)
			if !reflect.DeepEqual(gotRoles, wantRoles) || !reflect.DeepEqual(gotDesired, wantDesired) {
				t.Fatalf("dept=%q status=%s:\n got %v %+v\nwant %v %+v", d, s, gotRoles, gotDesired, wantRoles, wantDesired)
			}
		}
	}
}

// bruteForce is the straightforward reference implementation.
func bruteForce(id identity.Identity, policies []policy.Policy, grants []Grant) ([]string, map[string]Desired) {
	roles := policy.Evaluate(id, policies)
	desired := map[string]Desired{}
	for _, g := range grants {
		if !slices.Contains(roles, g.RoleID) {
			continue
		}
		d := desired[g.ApplicationID]
		d.ApplicationID = g.ApplicationID
		if !slices.Contains(d.Roles, g.RoleID) {
			d.Roles = append(d.Roles, g.RoleID)
		}
		if !slices.Contains(d.Entitlements, g.Entitlement) {
			d.Entitlements = append(d.Entitlements, g.Entitlement)
		}
		desired[g.ApplicationID] = d
	}
	for k, d := range desired {
		sort.Strings(d.Roles)
		sort.Strings(d.Entitlements)
		desired[k] = d
	}
	return roles, desired
}

func TestCalculateNoAccessWhenNotActive(t *testing.T) {
	policies := []policy.Policy{{Enabled: true, RoleID: "staff"}}
	grants := []Grant{{RoleID: "staff", ApplicationID: "portal", Entitlement: "viewer"}}
	for _, status := range []identity.Status{identity.StatusInactive, identity.StatusTerminated} {
		roles, desired := Calculate(identity.Identity{EmploymentStatus: status}, policies, grants)
		if len(roles) != 0 || len(desired) != 0 {
			t.Fatalf("%s: roles=%v desired=%v, want none", status, roles, desired)
		}
	}
}
