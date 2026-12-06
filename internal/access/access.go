// Package access models connected applications, what roles grant in them, and
// the desired access derived from identity attributes and policies.
package access

import (
	"net/url"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/danielkpl2/surf-spot/internal/apperr"
	"github.com/danielkpl2/surf-spot/internal/identity"
	"github.com/danielkpl2/surf-spot/internal/policy"
)

// Application is a connected target system.
type Application struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Type    string `json:"type"`
	BaseURL string `json:"baseUrl"`
	// ConsoleURL is the browser-facing URL of the application's own UI
	// (optional; defaults to the origin of BaseURL).
	ConsoleURL string    `json:"consoleUrl,omitempty"`
	Enabled    bool      `json:"enabled"`
	CreatedAt  time.Time `json:"createdAt"`
	UpdatedAt  time.Time `json:"updatedAt"`
}

func (a Application) Validate() error {
	v := apperr.Validation{}
	if strings.TrimSpace(a.Name) == "" {
		v["name"] = "required"
	}
	if a.Type != "scim" {
		v["type"] = "must be scim"
	}
	if u, err := url.Parse(a.BaseURL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		v["baseUrl"] = "must be an absolute http(s) URL"
	}
	return v.Err()
}

// Grant is one entitlement a role grants in an application.
type Grant struct {
	RoleID        string `json:"roleId"`
	ApplicationID string `json:"applicationId"`
	Entitlement   string `json:"entitlement"`
}

// Desired is the account an identity should have in one application. An
// application absent from the desired set should have no active account.
type Desired struct {
	ApplicationID string   `json:"applicationId"`
	Roles         []string `json:"roles"`
	Entitlements  []string `json:"entitlements"`
}

// Calculate resolves the roles granted to id into desired accounts, keyed by
// application ID. Entitlements from every granted role targeting the same
// application are merged into one sorted, deduplicated set. For many
// identities, build an Engine once and reuse it.
func Calculate(id identity.Identity, policies []policy.Policy, grants []Grant) (roles []string, desired map[string]Desired) {
	return NewEngine(policies, grants).Calculate(id)
}

// Engine is a policy catalog compiled for repeated evaluation: enabled
// policies indexed by normalised department condition, and grants indexed by
// role. Results are identical to evaluating every policy with
// policy.Policy.Matches; the index only skips policies that cannot match.
type Engine struct {
	byDepartment map[string][]policy.Policy // key: normalised department
	anyDept      []policy.Policy            // policies with no department condition
	grantsByRole map[string][]Grant
}

func NewEngine(policies []policy.Policy, grants []Grant) *Engine {
	e := &Engine{byDepartment: map[string][]policy.Policy{}, grantsByRole: map[string][]Grant{}}
	for _, p := range policies {
		if !p.Enabled {
			continue
		}
		if key := normalise(p.Department); key == "" {
			e.anyDept = append(e.anyDept, p)
		} else {
			e.byDepartment[key] = append(e.byDepartment[key], p)
		}
	}
	for _, g := range grants {
		e.grantsByRole[g.RoleID] = append(e.grantsByRole[g.RoleID], g)
	}
	return e
}

// Calculate is equivalent to the package-level Calculate.
func (e *Engine) Calculate(id identity.Identity) (roles []string, desired map[string]Desired) {
	desired = map[string]Desired{}
	if id.EmploymentStatus != identity.StatusActive {
		return []string{}, desired
	}
	roles = []string{}
	for _, list := range [][]policy.Policy{e.byDepartment[normalise(id.Department)], e.anyDept} {
		for _, p := range list {
			if p.Matches(id) && !slices.Contains(roles, p.RoleID) {
				roles = append(roles, p.RoleID)
			}
		}
	}
	sort.Strings(roles)
	for _, r := range roles {
		for _, g := range e.grantsByRole[r] {
			d := desired[g.ApplicationID]
			d.ApplicationID = g.ApplicationID
			if !slices.Contains(d.Roles, r) {
				d.Roles = append(d.Roles, r)
			}
			if !slices.Contains(d.Entitlements, g.Entitlement) {
				d.Entitlements = append(d.Entitlements, g.Entitlement)
			}
			desired[g.ApplicationID] = d
		}
	}
	for k, d := range desired {
		sort.Strings(d.Entitlements) // roles are already in sorted order
		desired[k] = d
	}
	return roles, desired
}

// normalise mirrors the case-insensitive, trimmed comparison in
// policy.Policy.Matches (which still makes the final decision).
func normalise(s string) string {
	return strings.ToLower(strings.TrimSpace(s))
}
