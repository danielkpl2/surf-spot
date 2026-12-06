package policy

import (
	"slices"
	"testing"

	"github.com/danielkpl2/surf-spot/internal/identity"
)

func TestEvaluate(t *testing.T) {
	eng := Policy{ID: "p1", Enabled: true, Department: "Engineering", EmploymentStatus: identity.StatusActive, RoleID: "engineering"}
	fin := Policy{ID: "p2", Enabled: true, Department: "Finance", RoleID: "finance"}
	all := Policy{ID: "p3", Enabled: true, RoleID: "everyone"}
	disabled := Policy{ID: "p4", Enabled: false, Department: "Engineering", RoleID: "disabled"}
	dupe := Policy{ID: "p5", Enabled: true, Department: "engineering", RoleID: "engineering"}
	policies := []Policy{eng, fin, all, disabled, dupe}

	person := func(dept string, status identity.Status) identity.Identity {
		return identity.Identity{ID: "i1", Department: dept, EmploymentStatus: status}
	}
	tests := []struct {
		name string
		id   identity.Identity
		want []string
	}{
		{"active engineer matches department and unconditional policies", person("Engineering", identity.StatusActive), []string{"engineering", "everyone"}},
		{"department match is case-insensitive and trimmed", person("  engineering ", identity.StatusActive), []string{"engineering", "everyone"}},
		{"finance employee", person("Finance", identity.StatusActive), []string{"everyone", "finance"}},
		{"unmatched department gets only unconditional roles", person("Sales", identity.StatusActive), []string{"everyone"}},
		{"inactive identities get nothing", person("Engineering", identity.StatusInactive), []string{}},
		{"terminated identities get nothing", person("Engineering", identity.StatusTerminated), []string{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Evaluate(tt.id, policies)
			if !slices.Equal(got, tt.want) {
				t.Fatalf("Evaluate = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestEvaluateIsDeterministic(t *testing.T) {
	policies := []Policy{
		{Enabled: true, RoleID: "c"}, {Enabled: true, RoleID: "a"}, {Enabled: true, RoleID: "b"},
	}
	id := identity.Identity{EmploymentStatus: identity.StatusActive}
	first := Evaluate(id, policies)
	for range 20 {
		if got := Evaluate(id, policies); !slices.Equal(got, first) {
			t.Fatalf("non-deterministic: %v vs %v", got, first)
		}
	}
	if !slices.Equal(first, []string{"a", "b", "c"}) {
		t.Fatalf("got %v, want sorted roles", first)
	}
}

func TestPolicyValidate(t *testing.T) {
	if err := (Policy{Name: "x", RoleID: "r"}).Validate(); err != nil {
		t.Fatalf("valid policy rejected: %v", err)
	}
	if err := (Policy{EmploymentStatus: "retired"}).Validate(); err == nil {
		t.Fatal("expected validation error")
	}
}
