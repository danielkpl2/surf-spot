package access

import (
	"reflect"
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
