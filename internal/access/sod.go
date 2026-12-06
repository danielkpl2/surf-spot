package access

import (
	"strings"

	"github.com/danielkpl2/surf-spot/internal/apperr"
)

// SoDRule is a separation-of-duties constraint: no identity may hold both
// entitlements in the application at the same time.
type SoDRule struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	ApplicationID string `json:"applicationId"`
	EntitlementA  string `json:"entitlementA"`
	EntitlementB  string `json:"entitlementB"`
	Description   string `json:"description"`
}

func (r SoDRule) Validate() error {
	v := apperr.Validation{}
	if strings.TrimSpace(r.Name) == "" {
		v["name"] = "required"
	}
	if r.ApplicationID == "" {
		v["applicationId"] = "required"
	}
	if r.EntitlementA == "" || r.EntitlementB == "" {
		v["entitlements"] = "both entitlements are required"
	} else if r.EntitlementA == r.EntitlementB {
		v["entitlements"] = "must be different"
	}
	return v.Err()
}

// Violation is a rule broken by an identity's desired access.
type Violation struct {
	RuleID        string    `json:"ruleId"`
	RuleName      string    `json:"ruleName"`
	ApplicationID string    `json:"applicationId"`
	Entitlements  [2]string `json:"entitlements"`
}

// CheckSoD returns the rules violated by desired, in rule order.
func CheckSoD(desired map[string]Desired, rules []SoDRule) []Violation {
	var out []Violation
	for _, r := range rules {
		d, ok := desired[r.ApplicationID]
		if !ok {
			continue
		}
		if contains(d.Entitlements, r.EntitlementA) && contains(d.Entitlements, r.EntitlementB) {
			out = append(out, Violation{RuleID: r.ID, RuleName: r.Name, ApplicationID: r.ApplicationID, Entitlements: [2]string{r.EntitlementA, r.EntitlementB}})
		}
	}
	return out
}

// ViolationsFor returns the violations affecting one application.
func ViolationsFor(vs []Violation, applicationID string) []Violation {
	var out []Violation
	for _, v := range vs {
		if v.ApplicationID == applicationID {
			out = append(out, v)
		}
	}
	return out
}

func contains(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}
