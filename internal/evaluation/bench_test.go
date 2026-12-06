package evaluation

import (
	"fmt"
	"testing"

	"github.com/danielkpl2/surf-spot/internal/access"
	"github.com/danielkpl2/surf-spot/internal/identity"
	"github.com/danielkpl2/surf-spot/internal/policy"
)

// Synthetic directory: 10k identities across 50 departments, 100 policies
// (two per department: one per-department role, one shared), 60 roles each
// granting 3 entitlements across 10 applications. ~1 in 10 identities is not
// active; half have an existing record.
type fixture struct {
	idents   []identity.Identity
	policies []policy.Policy
	grants   []access.Grant
	records  []Record
}

func newFixture(nIdentities int) fixture {
	const departments, roles, apps = 50, 60, 10
	var f fixture
	for r := range roles {
		for e := range 3 {
			f.grants = append(f.grants, access.Grant{
				RoleID:        fmt.Sprintf("role%02d", r),
				ApplicationID: fmt.Sprintf("app%d", (r+e)%apps),
				Entitlement:   fmt.Sprintf("ent%02d-%d", r, e),
			})
		}
	}
	for d := range departments {
		dept := fmt.Sprintf("Dept%02d", d)
		f.policies = append(f.policies,
			policy.Policy{ID: fmt.Sprintf("p%02da", d), Enabled: true, Department: dept, EmploymentStatus: identity.StatusActive, RoleID: fmt.Sprintf("role%02d", d)},
			policy.Policy{ID: fmt.Sprintf("p%02db", d), Enabled: d%5 != 0, Department: dept, RoleID: fmt.Sprintf("role%02d", 50+d%10)},
		)
	}
	for i := range nIdentities {
		status := identity.StatusActive
		if i%10 == 0 {
			status = identity.StatusTerminated
		}
		id := identity.Identity{
			ID: fmt.Sprintf("idn%05d", i), GivenName: "Person", FamilyName: fmt.Sprint(i),
			Department: fmt.Sprintf("dept%02d", i%departments), EmploymentStatus: status,
		}
		f.idents = append(f.idents, id)
		if i%2 == 0 {
			f.records = append(f.records, Record{IdentityID: id.ID, ApplicationID: fmt.Sprintf("app%d", i%apps), Active: true, Entitlements: []string{"stale"}})
		}
	}
	return f
}

func BenchmarkEvaluatePolicies(b *testing.B) {
	f := newFixture(1)
	id := f.idents[0]
	id.EmploymentStatus = identity.StatusActive
	b.ReportAllocs()
	for b.Loop() {
		policy.Evaluate(id, f.policies)
	}
}

func BenchmarkCalculateDesired(b *testing.B) {
	f := newFixture(1)
	id := f.idents[0]
	id.EmploymentStatus = identity.StatusActive
	b.ReportAllocs()
	for b.Loop() {
		access.Calculate(id, f.policies, f.grants)
	}
}

func BenchmarkEngineCalculate(b *testing.B) {
	f := newFixture(1)
	id := f.idents[0]
	id.EmploymentStatus = identity.StatusActive
	engine := access.NewEngine(f.policies, f.grants)
	b.ReportAllocs()
	for b.Loop() {
		engine.Calculate(id)
	}
}

func BenchmarkBatch10k(b *testing.B) {
	f := newFixture(10_000)
	b.ReportAllocs()
	for b.Loop() {
		Batch(f.idents, f.policies, f.grants, nil, f.records)
	}
}

func BenchmarkSimulate10k(b *testing.B) {
	f := newFixture(10_000)
	proposed := WithPolicy(f.policies, policy.Policy{ID: "p01a", Enabled: false, Department: "Dept01", RoleID: "role01"})
	b.ReportAllocs()
	for b.Loop() {
		Simulate(f.idents, f.policies, proposed, f.grants, nil)
	}
}

func TestFixtureIsRealistic(t *testing.T) {
	f := newFixture(1000)
	res := Batch(f.idents, f.policies, f.grants, nil, f.records)
	if res.InSync == res.Identities || len(res.NeedsChange) == 0 {
		t.Fatalf("fixture produces no work: %+v", res.InSync)
	}
	roles, desired := access.Calculate(f.idents[1], f.policies, f.grants)
	if len(roles) != 2 || len(desired) == 0 {
		t.Fatalf("identity 1: roles=%v desired=%v", roles, desired)
	}
}
