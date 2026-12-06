package httpapi_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/danielkpl2/surf-spot/internal/httpapi"
	"github.com/danielkpl2/surf-spot/internal/storage/sqlite"
	"github.com/danielkpl2/surf-spot/internal/testenv"
)

func newAPI(t *testing.T) (*httptest.Server, *testenv.Env) {
	t.Helper()
	env := testenv.New(t)
	mux := http.NewServeMux()
	httpapi.New(env.Store, env.Identities, env.Provisioning, env.Log).Routes(mux)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv, env
}

func do(t *testing.T, srv *httptest.Server, method, path string, body any, out any) int {
	t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, srv.URL+path, rd)
	req.Header.Set("X-Actor", "tester")
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if out != nil {
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			t.Fatalf("%s %s: decode: %v", method, path, err)
		}
	}
	return resp.StatusCode
}

type operation struct {
	ID        string `json:"id"`
	Operation string `json:"operation"`
	Status    string `json:"status"`
}

func TestLifecycleOverHTTP(t *testing.T) {
	srv, _ := newAPI(t)
	alice := "/api/identities/" + sqlite.SeedAliceID

	var res struct {
		Roles      []string    `json:"roles"`
		Operations []operation `json:"operations"`
	}
	if st := do(t, srv, "POST", alice+"/provision", nil, &res); st != 200 || res.Operations[0].Operation != "create" {
		t.Fatalf("provision: %d %+v", st, res)
	}

	var ident map[string]any
	do(t, srv, "GET", alice, nil, &ident)
	ident["employmentStatus"] = "terminated"
	if st := do(t, srv, "PUT", alice, ident, &ident); st != 200 || ident["employmentStatus"] != "terminated" {
		t.Fatalf("update: %d %+v", st, ident)
	}
	if st := do(t, srv, "POST", alice+"/provision", nil, &res); st != 200 || res.Operations[0].Operation != "deactivate" {
		t.Fatalf("deprovision: %d %+v", st, res)
	}

	var view struct {
		Applications []struct {
			Desired *struct{} `json:"desired"`
			Actual  *struct {
				Active bool `json:"active"`
			} `json:"actual"`
			InSync bool `json:"inSync"`
		} `json:"applications"`
	}
	do(t, srv, "GET", alice+"/access", nil, &view)
	if a := view.Applications[0]; a.Desired != nil || a.Actual == nil || a.Actual.Active || !a.InSync {
		t.Fatalf("access view: %+v", view)
	}

	var ops []operation
	do(t, srv, "GET", "/api/operations?identityId="+sqlite.SeedAliceID, nil, &ops)
	if len(ops) != 2 || ops[0].Operation != "deactivate" {
		t.Fatalf("operations: %+v", ops)
	}
	var events []struct {
		Actor  string `json:"actor"`
		Action string `json:"action"`
	}
	do(t, srv, "GET", "/api/audit?entityType=identity&entityId="+sqlite.SeedAliceID, nil, &events)
	if len(events) != 3 || events[0].Actor != "tester" || events[1].Action != "identity.status_changed" {
		t.Fatalf("audit: %+v", events)
	}
}

func TestRetryOverHTTP(t *testing.T) {
	srv, env := newAPI(t)
	env.FailNext(t, 1, false)
	var res struct {
		Operations []operation `json:"operations"`
	}
	do(t, srv, "POST", "/api/identities/"+sqlite.SeedAliceID+"/provision", nil, &res)
	failed := res.Operations[0]
	if failed.Status != "failed" {
		t.Fatalf("expected failure: %+v", failed)
	}
	var overview struct {
		FailedOperations int `json:"failedOperations"`
	}
	do(t, srv, "GET", "/api/overview", nil, &overview)
	if overview.FailedOperations != 1 {
		t.Fatalf("overview: %+v", overview)
	}
	var retried operation
	if st := do(t, srv, "POST", "/api/operations/"+failed.ID+"/retry", nil, &retried); st != 200 || retried.Status != "succeeded" {
		t.Fatalf("retry: %d %+v", st, retried)
	}
	if st := do(t, srv, "POST", "/api/operations/"+failed.ID+"/retry", nil, nil); st != http.StatusConflict {
		t.Fatalf("retry again: %d, want 409", st)
	}
	if st := do(t, srv, "POST", "/api/operations/op_missing/retry", nil, nil); st != http.StatusNotFound {
		t.Fatalf("retry missing: %d, want 404", st)
	}
}

func TestValidationAndErrors(t *testing.T) {
	srv, _ := newAPI(t)
	var body struct {
		Fields map[string]string `json:"fields"`
	}
	st := do(t, srv, "POST", "/api/identities", map[string]string{"givenName": "Bob", "email": "not-an-email", "employmentStatus": "retired"}, &body)
	if st != 400 || body.Fields["familyName"] == "" || body.Fields["email"] == "" || body.Fields["employmentStatus"] == "" {
		t.Fatalf("validation: %d %+v", st, body)
	}
	dup := map[string]string{"givenName": "A", "familyName": "S", "email": "alice@example.test"}
	if st := do(t, srv, "POST", "/api/identities", dup, nil); st != http.StatusConflict {
		t.Fatalf("duplicate: %d, want 409", st)
	}
	if st := do(t, srv, "GET", "/api/identities/idn_missing", nil, nil); st != 404 {
		t.Fatalf("missing: %d, want 404", st)
	}
	bad := map[string]string{"name": "Bad", "roleId": "role_missing"}
	if st := do(t, srv, "POST", "/api/policies", bad, nil); st != 400 {
		t.Fatalf("unknown role: %d, want 400", st)
	}
}

func TestBatchEvaluationAndProvisionAll(t *testing.T) {
	srv, _ := newAPI(t)
	type evalResp struct {
		Evaluation struct {
			Identities  int `json:"identities"`
			InSync      int `json:"inSync"`
			NeedsChange []struct {
				IdentityID string `json:"identityId"`
				Pending    []struct {
					Action string `json:"action"`
				} `json:"pending"`
			} `json:"needsChange"`
		} `json:"evaluation"`
	}
	var ev evalResp
	do(t, srv, "GET", "/api/evaluation", nil, &ev)
	if ev.Evaluation.Identities != 1 || len(ev.Evaluation.NeedsChange) != 1 || ev.Evaluation.NeedsChange[0].Pending[0].Action != "create" {
		t.Fatalf("before: %+v", ev)
	}

	var batch struct {
		Identities int            `json:"identities"`
		Counts     map[string]int `json:"counts"`
		Failed     int            `json:"failed"`
	}
	if st := do(t, srv, "POST", "/api/provision", nil, &batch); st != 200 || batch.Counts["create"] != 1 || batch.Failed != 0 {
		t.Fatalf("provision all: %d %+v", st, batch)
	}
	ev = evalResp{}
	do(t, srv, "GET", "/api/evaluation", nil, &ev)
	if ev.Evaluation.InSync != 1 || len(ev.Evaluation.NeedsChange) != 0 {
		t.Fatalf("after: %+v", ev)
	}
	batch.Counts = nil
	do(t, srv, "POST", "/api/provision", nil, &batch)
	if batch.Counts["noop"] != 1 || batch.Counts["create"] != 0 {
		t.Fatalf("second run: %+v", batch)
	}
}

func TestSimulatePolicyChange(t *testing.T) {
	srv, _ := newAPI(t)
	var res struct {
		Simulation struct {
			Losses   int `json:"losses"`
			Affected []struct {
				IdentityID string `json:"identityId"`
				Changes    []struct {
					Lost          []string `json:"lost"`
					AccessRemoved bool     `json:"accessRemoved"`
				} `json:"changes"`
			} `json:"affected"`
		} `json:"simulation"`
	}
	disable := map[string]any{"id": sqlite.SeedPolicyEngineering, "name": "Active Engineering employees", "enabled": false,
		"department": "Engineering", "employmentStatus": "active", "roleId": sqlite.SeedRoleEngineering}
	if st := do(t, srv, "POST", "/api/policies/simulate", disable, &res); st != 200 {
		t.Fatalf("simulate: %d", st)
	}
	s := res.Simulation
	if s.Losses != 1 || len(s.Affected) != 1 || s.Affected[0].IdentityID != sqlite.SeedAliceID || !s.Affected[0].Changes[0].AccessRemoved {
		t.Fatalf("simulation: %+v", s)
	}
	// Nothing was saved.
	var pol struct {
		Enabled bool `json:"enabled"`
	}
	var pols []struct {
		ID      string `json:"id"`
		Enabled bool   `json:"enabled"`
	}
	do(t, srv, "GET", "/api/policies", nil, &pols)
	for _, p := range pols {
		if p.ID == sqlite.SeedPolicyEngineering {
			pol.Enabled = p.Enabled
		}
	}
	if !pol.Enabled {
		t.Fatal("simulation modified the policy")
	}
	if st := do(t, srv, "POST", "/api/policies/simulate", map[string]string{"name": "x", "roleId": "role_missing"}, nil); st != 400 {
		t.Fatalf("unknown role: %d, want 400", st)
	}
	if st := do(t, srv, "POST", "/api/policies/simulate", map[string]string{"id": "pol_missing", "name": "x", "roleId": sqlite.SeedRoleFinance}, nil); st != 404 {
		t.Fatalf("unknown policy: %d, want 404", st)
	}
}

func TestCreateIdentityRoleAndPolicy(t *testing.T) {
	srv, _ := newAPI(t)
	var role struct {
		ID string `json:"id"`
	}
	st := do(t, srv, "POST", "/api/roles", map[string]any{
		"name": "sales", "grants": []map[string]string{{"applicationId": sqlite.SeedAppID, "entitlement": "crm"}},
	}, &role)
	if st != 201 {
		t.Fatalf("role: %d", st)
	}
	if st := do(t, srv, "POST", "/api/policies", map[string]string{"name": "Sales", "department": "Sales", "roleId": role.ID}, nil); st != 201 {
		t.Fatalf("policy: %d", st)
	}
	var bob struct {
		ID string `json:"id"`
	}
	if st := do(t, srv, "POST", "/api/identities", map[string]string{"givenName": "Bob", "familyName": "Jones", "email": "Bob@Example.test", "department": "Sales"}, &bob); st != 201 {
		t.Fatalf("identity: %d", st)
	}
	var res struct {
		Roles      []string    `json:"roles"`
		Operations []operation `json:"operations"`
	}
	do(t, srv, "POST", "/api/identities/"+bob.ID+"/provision", nil, &res)
	if len(res.Roles) != 1 || res.Roles[0] != role.ID || res.Operations[0].Operation != "create" {
		t.Fatalf("provision bob: %+v", res)
	}
}

func TestSoDRulesAPI(t *testing.T) {
	srv, _ := newAPI(t)
	var rules []struct {
		ID string `json:"id"`
	}
	if do(t, srv, "GET", "/api/sod-rules", nil, &rules); len(rules) != 1 || rules[0].ID != sqlite.SeedSoDRuleID {
		t.Fatalf("seeded rules: %+v", rules)
	}
	rule := map[string]string{"name": "No self-approval", "applicationId": sqlite.SeedAppID, "entitlementA": "requester", "entitlementB": "approver"}
	if st := do(t, srv, "POST", "/api/sod-rules", rule, nil); st != 201 {
		t.Fatalf("create: %d", st)
	}
	rule["name"], rule["entitlementB"] = "Bad", "requester"
	if st := do(t, srv, "POST", "/api/sod-rules", rule, nil); st != 400 {
		t.Fatalf("same entitlements: %d, want 400", st)
	}
}
