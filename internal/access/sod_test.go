package access

import "testing"

func TestCheckSoD(t *testing.T) {
	rules := []SoDRule{
		{ID: "r1", Name: "dev vs finance", ApplicationID: "portal", EntitlementA: "developer", EntitlementB: "finance"},
		{ID: "r2", Name: "other app", ApplicationID: "erp", EntitlementA: "developer", EntitlementB: "finance"},
	}
	clean := map[string]Desired{"portal": {ApplicationID: "portal", Entitlements: []string{"developer"}}}
	if vs := CheckSoD(clean, rules); len(vs) != 0 {
		t.Fatalf("unexpected violations: %+v", vs)
	}
	toxic := map[string]Desired{
		"portal": {ApplicationID: "portal", Entitlements: []string{"developer", "finance"}},
		"wiki":   {ApplicationID: "wiki", Entitlements: []string{"developer", "finance"}},
	}
	vs := CheckSoD(toxic, rules)
	if len(vs) != 1 || vs[0].RuleID != "r1" || vs[0].ApplicationID != "portal" {
		t.Fatalf("violations = %+v", vs)
	}
	if len(ViolationsFor(vs, "portal")) != 1 || len(ViolationsFor(vs, "wiki")) != 0 {
		t.Fatal("ViolationsFor filtered incorrectly")
	}
}

func TestSoDRuleValidate(t *testing.T) {
	if (SoDRule{Name: "x", ApplicationID: "a", EntitlementA: "p", EntitlementB: "q"}).Validate() != nil {
		t.Fatal("valid rule rejected")
	}
	if (SoDRule{Name: "x", ApplicationID: "a", EntitlementA: "p", EntitlementB: "p"}).Validate() == nil {
		t.Fatal("identical entitlements accepted")
	}
}
