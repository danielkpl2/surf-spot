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
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Type      string    `json:"type"`
	BaseURL   string    `json:"baseUrl"`
	Enabled   bool      `json:"enabled"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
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
// application are merged into one sorted, deduplicated set.
func Calculate(id identity.Identity, policies []policy.Policy, grants []Grant) (roles []string, desired map[string]Desired) {
	roles = policy.Evaluate(id, policies)
	desired = map[string]Desired{}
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
