package access

import (
	"github.com/danielkpl2/surf-spot/internal/identity"
	"github.com/danielkpl2/surf-spot/internal/policy"
)

// Catalog is everything the policy engine needs besides the identities. It is
// sent with every decision request, so the decision service stays stateless.
type Catalog struct {
	Policies []policy.Policy `json:"policies"`
	Grants   []Grant         `json:"grants"`
	Rules    []SoDRule       `json:"sodRules"`
}

// Decision is the policy engine's verdict for one identity.
type Decision struct {
	IdentityID string             `json:"identityId"`
	Roles      []string           `json:"roles"`
	Desired    map[string]Desired `json:"desired"`
	Violations []Violation        `json:"violations"`
}

// Decide evaluates identities against cat. Identities must already be
// effective (identity.Effective), since owners are not part of the request.
func Decide(cat Catalog, idents []identity.Identity) []Decision {
	engine := NewEngine(cat.Policies, cat.Grants)
	out := make([]Decision, len(idents))
	for i, id := range idents {
		roles, desired := engine.Calculate(id)
		violations := CheckSoD(desired, cat.Rules)
		if violations == nil {
			violations = []Violation{}
		}
		out[i] = Decision{IdentityID: id.ID, Roles: roles, Desired: desired, Violations: violations}
	}
	return out
}
