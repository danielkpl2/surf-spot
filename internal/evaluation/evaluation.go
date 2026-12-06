// Package evaluation runs the policy engine over every identity at once:
// batch evaluation against the platform's provisioning records, and "what-if"
// simulation of a policy change. Everything here is pure (no I/O), so it can
// be benchmarked and, later, run as a separate stateless service.
package evaluation

import (
	"slices"
	"sort"

	"github.com/danielkpl2/surf-spot/internal/access"
	"github.com/danielkpl2/surf-spot/internal/identity"
	"github.com/danielkpl2/surf-spot/internal/policy"
)

// Record is the platform's last known state of an identity's account in an
// application.
type Record struct {
	IdentityID    string
	ApplicationID string
	Active        bool
	Entitlements  []string
}

// Action is what reconciliation is expected to do, judged from records only
// (a live reconcile may find more, e.g. drift or attribute changes).
type Action string

const (
	ActionCreate     Action = "create"
	ActionUpdate     Action = "update"
	ActionDeactivate Action = "deactivate"
)

type PendingChange struct {
	ApplicationID string   `json:"applicationId"`
	Action        Action   `json:"action"`
	Desired       []string `json:"desired"`  // desired entitlements (empty if no access)
	Recorded      []string `json:"recorded"` // entitlements in the platform's record
}

type IdentityEvaluation struct {
	IdentityID string             `json:"identityId"`
	Name       string             `json:"name"`
	Roles      []string           `json:"roles"`
	Pending    []PendingChange    `json:"pending"`
	Violations []access.Violation `json:"violations"`
}

type BatchResult struct {
	Identities int `json:"identities"`
	InSync     int `json:"inSync"`
	Violations int `json:"violations"` // identities whose desired access breaks SoD rules
	// NeedsChange lists identities whose desired access differs from records
	// or violates separation-of-duties rules.
	NeedsChange []IdentityEvaluation `json:"needsChange"`
}

// Batch evaluates every identity and compares desired access with records.
func Batch(idents []identity.Identity, policies []policy.Policy, grants []access.Grant, rules []access.SoDRule, records []Record) BatchResult {
	byIdentity := map[string]map[string]Record{}
	for _, r := range records {
		if byIdentity[r.IdentityID] == nil {
			byIdentity[r.IdentityID] = map[string]Record{}
		}
		byIdentity[r.IdentityID][r.ApplicationID] = r
	}
	res := BatchResult{Identities: len(idents), NeedsChange: []IdentityEvaluation{}}
	engine := access.NewEngine(policies, grants)
	owners := ownerIndex(idents)
	for _, id := range idents {
		roles, desired := engine.Calculate(identity.Effective(id, owners[id.OwnerID]))
		pending := pendingChanges(desired, byIdentity[id.ID])
		violations := access.CheckSoD(desired, rules)
		if len(violations) > 0 {
			res.Violations++
		}
		if len(pending) == 0 && len(violations) == 0 {
			res.InSync++
			continue
		}
		res.NeedsChange = append(res.NeedsChange, IdentityEvaluation{
			IdentityID: id.ID, Name: fullName(id), Roles: roles, Pending: nonNilPending(pending), Violations: nonNilViolations(violations),
		})
	}
	return res
}

func pendingChanges(desired map[string]access.Desired, recs map[string]Record) []PendingChange {
	var out []PendingChange
	for _, appID := range unionKeys(desired, recs) {
		d, want := desired[appID]
		r, have := recs[appID]
		var action Action
		switch {
		case want && !have:
			action = ActionCreate
		case want && (!r.Active || !sameSet(d.Entitlements, r.Entitlements)):
			action = ActionUpdate
		case !want && have && r.Active:
			action = ActionDeactivate
		default:
			continue
		}
		out = append(out, PendingChange{ApplicationID: appID, Action: action, Desired: nonNil(d.Entitlements), Recorded: nonNil(r.Entitlements)})
	}
	return out
}

// AccessChange is how one identity's access to one application would change.
type AccessChange struct {
	ApplicationID string   `json:"applicationId"`
	Gained        []string `json:"gained"`
	Lost          []string `json:"lost"`
	// AccessGranted / AccessRemoved: the identity gains or loses any access
	// to the application (an account would be created/reactivated or deactivated).
	AccessGranted bool `json:"accessGranted"`
	AccessRemoved bool `json:"accessRemoved"`
}

type Impact struct {
	IdentityID  string         `json:"identityId"`
	Name        string         `json:"name"`
	RolesBefore []string       `json:"rolesBefore"`
	RolesAfter  []string       `json:"rolesAfter"`
	Changes     []AccessChange `json:"changes"`
	// NewViolations are SoD violations the change would introduce.
	NewViolations []access.Violation `json:"newViolations"`
}

type Simulation struct {
	Identities int      `json:"identities"`
	Affected   []Impact `json:"affected"`
	Gains      int      `json:"gains"`  // entitlements gained, summed over identities
	Losses     int      `json:"losses"` // entitlements lost, summed over identities
	// NewViolations counts identities who would newly break an SoD rule.
	NewViolations int `json:"newViolations"`
}

// Simulate compares desired access under the current policies with desired
// access under proposed (the full policy set after the change).
func Simulate(idents []identity.Identity, current, proposed []policy.Policy, grants []access.Grant, rules []access.SoDRule) Simulation {
	sim := Simulation{Identities: len(idents), Affected: []Impact{}}
	currentEngine, proposedEngine := access.NewEngine(current, grants), access.NewEngine(proposed, grants)
	owners := ownerIndex(idents)
	for _, id := range idents {
		eff := identity.Effective(id, owners[id.OwnerID])
		rolesBefore, before := currentEngine.Calculate(eff)
		rolesAfter, after := proposedEngine.Calculate(eff)
		changes := diff(before, after)
		if len(changes) == 0 && slices.Equal(rolesBefore, rolesAfter) {
			continue
		}
		newViolations := newViolations(access.CheckSoD(before, rules), access.CheckSoD(after, rules))
		if len(newViolations) > 0 {
			sim.NewViolations++
		}
		for _, c := range changes {
			sim.Gains += len(c.Gained)
			sim.Losses += len(c.Lost)
		}
		sim.Affected = append(sim.Affected, Impact{
			IdentityID: id.ID, Name: fullName(id), RolesBefore: rolesBefore, RolesAfter: rolesAfter, Changes: changes,
			NewViolations: newViolations,
		})
	}
	return sim
}

// WithPolicy returns policies with p replacing the policy of the same ID, or
// appended if p is new.
func WithPolicy(policies []policy.Policy, p policy.Policy) []policy.Policy {
	out := slices.Clone(policies)
	for i := range out {
		if p.ID != "" && out[i].ID == p.ID {
			out[i] = p
			return out
		}
	}
	return append(out, p)
}

func diff(before, after map[string]access.Desired) []AccessChange {
	changes := []AccessChange{}
	for _, appID := range unionKeys(before, after) {
		b, hadAccess := before[appID]
		a, hasAccess := after[appID]
		c := AccessChange{
			ApplicationID: appID,
			Gained:        minus(a.Entitlements, b.Entitlements),
			Lost:          minus(b.Entitlements, a.Entitlements),
			AccessGranted: hasAccess && !hadAccess,
			AccessRemoved: hadAccess && !hasAccess,
		}
		if len(c.Gained) > 0 || len(c.Lost) > 0 || c.AccessGranted || c.AccessRemoved {
			changes = append(changes, c)
		}
	}
	return changes
}

func unionKeys[A, B any](a map[string]A, b map[string]B) []string {
	keys := make([]string, 0, len(a)+len(b))
	for k := range a {
		keys = append(keys, k)
	}
	for k := range b {
		if _, ok := a[k]; !ok {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	return keys
}

// minus returns the elements of a not in b, preserving a's (sorted) order.
func minus(a, b []string) []string {
	out := []string{}
	for _, v := range a {
		if !slices.Contains(b, v) {
			out = append(out, v)
		}
	}
	return out
}

func sameSet(a, b []string) bool {
	return len(minus(a, b)) == 0 && len(minus(b, a)) == 0
}

// ownerIndex maps identity IDs to identities, for owner lookups.
func ownerIndex(idents []identity.Identity) map[string]*identity.Identity {
	m := make(map[string]*identity.Identity, len(idents))
	for i := range idents {
		m[idents[i].ID] = &idents[i]
	}
	return m
}

func newViolations(before, after []access.Violation) []access.Violation {
	out := []access.Violation{}
	for _, v := range after {
		if !slices.ContainsFunc(before, func(b access.Violation) bool { return b.RuleID == v.RuleID }) {
			out = append(out, v)
		}
	}
	return out
}

func nonNilPending(p []PendingChange) []PendingChange {
	if p == nil {
		return []PendingChange{}
	}
	return p
}

func nonNilViolations(v []access.Violation) []access.Violation {
	if v == nil {
		return []access.Violation{}
	}
	return v
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func fullName(id identity.Identity) string {
	return id.GivenName + " " + id.FamilyName
}
