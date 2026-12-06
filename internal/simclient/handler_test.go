package simclient

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/danielkpl2/surf-spot/internal/scim"
	"github.com/danielkpl2/surf-spot/internal/storage/sqlite"
	"github.com/danielkpl2/surf-spot/migrations"
)

func newServer(t *testing.T) *httptest.Server {
	t.Helper()
	db, err := sqlite.Open(context.Background(), filepath.Join(t.TempDir(), "client.db"), migrations.Client())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	srv := httptest.NewServer(New(db, "tok", "http://client.test/scim/v2", slog.New(slog.NewTextHandler(io.Discard, nil))).Handler())
	t.Cleanup(srv.Close)
	return srv
}

func call(t *testing.T, srv *httptest.Server, method, path, token, body string) (int, []byte) {
	t.Helper()
	req, _ := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, b
}

func TestRequiresBearerToken(t *testing.T) {
	srv := newServer(t)
	for _, tok := range []string{"", "wrong"} {
		if status, _ := call(t, srv, "GET", "/scim/v2/Users", tok, ""); status != http.StatusUnauthorized {
			t.Fatalf("token %q: status %d, want 401", tok, status)
		}
	}
}

func TestUserLifecycle(t *testing.T) {
	srv := newServer(t)
	status, body := call(t, srv, "POST", "/scim/v2/Users", "tok", `{"schemas":["`+scim.SchemaUser+`"],"externalId":"idn_1","userName":"a@x.test",
		"name":{"givenName":"A","familyName":"B"},"emails":[{"value":"a@x.test","primary":true}],"entitlements":[{"value":"dev"},{"value":"dev"}]}`)
	if status != http.StatusCreated {
		t.Fatalf("create: %d %s", status, body)
	}
	var created scim.User
	json.Unmarshal(body, &created)
	if created.ID == "" || created.Active == nil || !*created.Active || len(created.Entitlements) != 1 {
		t.Fatalf("unexpected created user: %s", body)
	}

	if status, _ := call(t, srv, "POST", "/scim/v2/Users", "tok", `{"externalId":"idn_1","userName":"other@x.test"}`); status != http.StatusConflict {
		t.Fatalf("duplicate externalId: status %d, want 409", status)
	}

	status, body = call(t, srv, "GET", `/scim/v2/Users?filter=externalId+eq+%22idn_1%22`, "tok", "")
	var list scim.ListResponse
	json.Unmarshal(body, &list)
	if status != http.StatusOK || list.TotalResults != 1 || list.Resources[0].ID != created.ID {
		t.Fatalf("filter: %d %s", status, body)
	}
	if status, _ := call(t, srv, "GET", `/scim/v2/Users?filter=emails+co+%22x%22`, "tok", ""); status != http.StatusBadRequest {
		t.Fatalf("unsupported filter: status %d, want 400", status)
	}

	status, body = call(t, srv, "PATCH", "/scim/v2/Users/"+created.ID, "tok", `{"schemas":["`+scim.SchemaPatchOp+`"],"Operations":[
		{"op":"replace","path":"active","value":false},{"op":"Replace","path":"entitlements","value":[{"value":"finance"}]}]}`)
	var patched scim.User
	json.Unmarshal(body, &patched)
	if status != http.StatusOK || *patched.Active || scim.Values(patched.Entitlements)[0] != "finance" || patched.Meta.Version != `W/"2"` {
		t.Fatalf("patch: %d %s", status, body)
	}

	if status, _ := call(t, srv, "PATCH", "/scim/v2/Users/"+created.ID, "tok", `{"Operations":[{"op":"remove","path":"title"}]}`); status != http.StatusBadRequest {
		t.Fatalf("unsupported op: status %d, want 400", status)
	}
	if status, _ := call(t, srv, "GET", "/scim/v2/Users/nope", "tok", ""); status != http.StatusNotFound {
		t.Fatalf("missing user: status %d, want 404", status)
	}
}

func TestFailNextAffectsWritesOnly(t *testing.T) {
	srv := newServer(t)
	if status, _ := call(t, srv, "POST", "/admin/fail-next", "", `{"count":2,"status":500}`); status != http.StatusOK {
		t.Fatalf("arm: %d", status)
	}
	if status, _ := call(t, srv, "GET", "/scim/v2/Users", "tok", ""); status != http.StatusOK {
		t.Fatalf("read during write-only failure: status %d, want 200", status)
	}
	for i := range 2 {
		status, body := call(t, srv, "POST", "/scim/v2/Users", "tok", `{"userName":"u`+string(rune('a'+i))+`"}`)
		var e scim.Error
		json.Unmarshal(body, &e)
		if status != 500 || e.Status != "500" {
			t.Fatalf("expected injected failure, got %d %s", status, body)
		}
	}
	if status, _ := call(t, srv, "POST", "/scim/v2/Users", "tok", `{"userName":"ok"}`); status != http.StatusCreated {
		t.Fatalf("after failures: status %d, want 201", status)
	}
}

func TestFailNextIncludingReads(t *testing.T) {
	srv := newServer(t)
	call(t, srv, "POST", "/admin/fail-next", "", `{"includeReads":true}`)
	if status, _ := call(t, srv, "GET", "/scim/v2/Users", "tok", ""); status != http.StatusServiceUnavailable {
		t.Fatalf("read: status %d, want 503", status)
	}
	if status, _ := call(t, srv, "GET", "/scim/v2/Users", "tok", ""); status != http.StatusOK {
		t.Fatalf("after failure: status %d, want 200", status)
	}
}
