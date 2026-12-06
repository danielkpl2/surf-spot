// Package policy holds roles and the attribute-based policy evaluator.
package policy

import (
	"sort"
	"strings"
	"time"

	"github.com/danielkpl2/surf-spot/internal/apperr"
	"github.com/danielkpl2/surf-spot/internal/identity"
)

type Role struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

func (r Role) Validate() error {
	v := apperr.Validation{}
	if strings.TrimSpace(r.Name) == "" {
		v["name"] = "required"
	}
	return v.Err()
}

// Policy grants RoleID to identities matching every populated condition.
type Policy struct {
	ID               string          `json:"id"`
	Name             string          `json:"name"`
	Enabled          bool            `json:"enabled"`
	Department       string          `json:"department"`
	EmploymentStatus identity.Status `json:"employmentStatus"`
	Kind             identity.Kind   `json:"kind"` // "" = any kind
	RoleID           string          `json:"roleId"`
	CreatedAt        time.Time       `json:"createdAt"`
	UpdatedAt        time.Time       `json:"updatedAt"`
}

func (p Policy) Validate() error {
	v := apperr.Validation{}
	if strings.TrimSpace(p.Name) == "" {
		v["name"] = "required"
	}
	if p.RoleID == "" {
		v["roleId"] = "required"
	}
	if p.EmploymentStatus != "" && !p.EmploymentStatus.Valid() {
		v["employmentStatus"] = "must be empty, active, inactive or terminated"
	}
	if p.Kind != "" && !p.Kind.Valid() {
		v["kind"] = "must be empty, human, service or agent"
	}
	return v.Err()
}

// Matches reports whether p applies to id. Only active identities can match;
// empty conditions match anything; comparisons are case-insensitive.
func (p Policy) Matches(id identity.Identity) bool {
	if !p.Enabled || id.EmploymentStatus != identity.StatusActive {
		return false
	}
	kind := id.Kind
	if kind == "" {
		kind = identity.KindHuman
	}
	return condition(p.Department, id.Department) && condition(string(p.EmploymentStatus), string(id.EmploymentStatus)) &&
		condition(string(p.Kind), string(kind))
}

func condition(want, got string) bool {
	want = strings.TrimSpace(want)
	return want == "" || strings.EqualFold(want, strings.TrimSpace(got))
}

// Evaluate returns the sorted, deduplicated role IDs granted to id.
func Evaluate(id identity.Identity, policies []Policy) []string {
	set := map[string]bool{}
	for _, p := range policies {
		if p.Matches(id) {
			set[p.RoleID] = true
		}
	}
	roles := make([]string, 0, len(set))
	for r := range set {
		roles = append(roles, r)
	}
	sort.Strings(roles)
	return roles
}
