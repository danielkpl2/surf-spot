// Package httpapi exposes the platform's JSON API.
package httpapi

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/danielkpl2/surf-spot/internal/access"
	"github.com/danielkpl2/surf-spot/internal/apperr"
	"github.com/danielkpl2/surf-spot/internal/audit"
	"github.com/danielkpl2/surf-spot/internal/evaluation"
	"github.com/danielkpl2/surf-spot/internal/identity"
	"github.com/danielkpl2/surf-spot/internal/obs"
	"github.com/danielkpl2/surf-spot/internal/policy"
	"github.com/danielkpl2/surf-spot/internal/provisioning"
	"github.com/danielkpl2/surf-spot/internal/storage/sqlite"
)

// DefaultActor is recorded in the audit log when no X-Actor header is sent.
const DefaultActor = "demo-user"

type API struct {
	// AutoProvision reports whether the outbox worker is running.
	AutoProvision bool

	store        *sqlite.Store
	identities   *identity.Service
	provisioning *provisioning.Service
	log          *slog.Logger
}

func New(store *sqlite.Store, ids *identity.Service, prov *provisioning.Service, log *slog.Logger) *API {
	return &API{store: store, identities: ids, provisioning: prov, log: log}
}

// Routes registers the API under /api on mux.
func (a *API) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/health", a.health)
	mux.HandleFunc("GET /api/overview", a.overview)

	mux.HandleFunc("GET /api/identities", a.listIdentities)
	mux.HandleFunc("POST /api/identities", a.createIdentity)
	mux.HandleFunc("GET /api/identities/{id}", a.getIdentity)
	mux.HandleFunc("PUT /api/identities/{id}", a.updateIdentity)
	mux.HandleFunc("POST /api/identities/{id}/provision", a.provision)
	mux.HandleFunc("GET /api/identities/{id}/access", a.accessView)

	mux.HandleFunc("GET /api/roles", a.listRoles)
	mux.HandleFunc("POST /api/roles", a.createRole)
	mux.HandleFunc("GET /api/policies", a.listPolicies)
	mux.HandleFunc("POST /api/policies", a.createPolicy)
	mux.HandleFunc("PUT /api/policies/{id}", a.updatePolicy)
	mux.HandleFunc("POST /api/policies/simulate", a.simulatePolicy)
	mux.HandleFunc("GET /api/evaluation", a.evaluateAll)
	mux.HandleFunc("GET /api/sod-rules", a.listSoDRules)
	mux.HandleFunc("POST /api/sod-rules", a.createSoDRule)
	mux.HandleFunc("POST /api/provision", a.provisionAll)
	mux.HandleFunc("GET /api/applications", a.listApplications)
	mux.HandleFunc("POST /api/applications", a.createApplication)
	mux.HandleFunc("GET /api/applications/{id}/status", a.applicationStatus)

	mux.HandleFunc("GET /api/accounts", a.listAccounts)
	mux.HandleFunc("GET /api/operations", a.listOperations)
	mux.HandleFunc("POST /api/operations/{id}/retry", a.retry)
	mux.HandleFunc("GET /api/audit", a.listAudit)
	mux.HandleFunc("GET /api/outbox", a.listOutbox)

	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusNotFound, errorBody{Error: "no such endpoint"})
	})
}

func (a *API) health(w http.ResponseWriter, r *http.Request) {
	if err := a.store.Ping(r.Context()); err != nil {
		a.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (a *API) overview(w http.ResponseWriter, r *http.Request) {
	respond(a, w, http.StatusOK)(a.store.Overview(r.Context()))
}

// --- identities ---

func (a *API) listIdentities(w http.ResponseWriter, r *http.Request) {
	respond(a, w, http.StatusOK)(a.identities.List(r.Context()))
}

func (a *API) getIdentity(w http.ResponseWriter, r *http.Request) {
	respond(a, w, http.StatusOK)(a.identities.Get(r.Context(), r.PathValue("id")))
}

func (a *API) createIdentity(w http.ResponseWriter, r *http.Request) {
	var in identity.Input
	if !a.decode(w, r, &in) {
		return
	}
	respond(a, w, http.StatusCreated)(a.identities.Create(r.Context(), actor(r), in))
}

func (a *API) updateIdentity(w http.ResponseWriter, r *http.Request) {
	var in identity.Input
	if !a.decode(w, r, &in) {
		return
	}
	respond(a, w, http.StatusOK)(a.identities.Update(r.Context(), actor(r), r.PathValue("id"), in))
}

func (a *API) provision(w http.ResponseWriter, r *http.Request) {
	respond(a, w, http.StatusOK)(a.provisioning.Provision(r.Context(), actor(r), r.PathValue("id")))
}

func (a *API) accessView(w http.ResponseWriter, r *http.Request) {
	respond(a, w, http.StatusOK)(a.provisioning.Access(r.Context(), r.PathValue("id")))
}

// --- roles, policies, applications ---

func (a *API) listRoles(w http.ResponseWriter, r *http.Request) {
	respond(a, w, http.StatusOK)(a.store.ListRoles(r.Context()))
}

func (a *API) createRole(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name        string `json:"name"`
		Description string `json:"description"`
		Grants      []struct {
			ApplicationID string `json:"applicationId"`
			Entitlement   string `json:"entitlement"`
		} `json:"grants"`
	}
	if !a.decode(w, r, &in) {
		return
	}
	role := policy.Role{Name: strings.TrimSpace(in.Name), Description: strings.TrimSpace(in.Description)}
	if err := role.Validate(); err != nil {
		a.fail(w, err)
		return
	}
	grants := make([]access.Grant, 0, len(in.Grants))
	for _, g := range in.Grants {
		g.Entitlement = strings.TrimSpace(g.Entitlement)
		if g.ApplicationID == "" || g.Entitlement == "" {
			a.fail(w, apperr.Validation{"grants": "each grant needs applicationId and entitlement"})
			return
		}
		grants = append(grants, access.Grant{ApplicationID: g.ApplicationID, Entitlement: g.Entitlement})
	}
	created, err := a.store.CreateRole(r.Context(), role, grants)
	if err == nil {
		err = a.audit(r, "role.created", "role", created.ID, created)
	}
	respond(a, w, http.StatusCreated)(created, err)
}

type policyInput struct {
	Name             string          `json:"name"`
	Enabled          *bool           `json:"enabled"`
	Department       string          `json:"department"`
	EmploymentStatus identity.Status `json:"employmentStatus"`
	Kind             identity.Kind   `json:"kind"`
	RoleID           string          `json:"roleId"`
}

func (in policyInput) policy(id string) policy.Policy {
	return policy.Policy{
		ID: id, Name: strings.TrimSpace(in.Name), Enabled: in.Enabled == nil || *in.Enabled,
		Department: strings.TrimSpace(in.Department), EmploymentStatus: in.EmploymentStatus, Kind: in.Kind, RoleID: in.RoleID,
	}
}

func (a *API) listPolicies(w http.ResponseWriter, r *http.Request) {
	respond(a, w, http.StatusOK)(a.store.ListPolicies(r.Context()))
}

func (a *API) createPolicy(w http.ResponseWriter, r *http.Request) {
	var in policyInput
	if !a.decode(w, r, &in) {
		return
	}
	p := in.policy("")
	if err := p.Validate(); err != nil {
		a.fail(w, err)
		return
	}
	created, err := a.store.CreatePolicy(r.Context(), p)
	if err == nil {
		err = a.audit(r, "policy.created", "policy", created.ID, created)
	}
	respond(a, w, http.StatusCreated)(created, err)
}

func (a *API) updatePolicy(w http.ResponseWriter, r *http.Request) {
	var in policyInput
	if !a.decode(w, r, &in) {
		return
	}
	p := in.policy(r.PathValue("id"))
	if err := p.Validate(); err != nil {
		a.fail(w, err)
		return
	}
	updated, err := a.store.UpdatePolicy(r.Context(), p)
	if err == nil {
		err = a.audit(r, "policy.updated", "policy", updated.ID, updated)
	}
	respond(a, w, http.StatusOK)(updated, err)
}

// simulatePolicy reports the impact of creating (no id) or replacing (id) a
// policy without saving it.
func (a *API) simulatePolicy(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID string `json:"id"`
		policyInput
	}
	if !a.decode(w, r, &in) {
		return
	}
	p := in.policy(in.ID)
	if err := p.Validate(); err != nil {
		a.fail(w, err)
		return
	}
	ctx := r.Context()
	if p.ID != "" {
		if _, err := a.store.GetPolicy(ctx, p.ID); err != nil {
			a.fail(w, err)
			return
		}
	}
	roles, err := a.store.ListRoles(ctx)
	if err != nil {
		a.fail(w, err)
		return
	}
	if !slices.ContainsFunc(roles, func(rg sqlite.RoleWithGrants) bool { return rg.ID == p.RoleID }) {
		a.fail(w, apperr.Validation{"roleId": "unknown role"})
		return
	}
	data, err := a.loadEvaluationInputs(r)
	if err != nil {
		a.fail(w, err)
		return
	}
	sim := evaluation.Simulate(data.identities, data.policies, evaluation.WithPolicy(data.policies, p), data.grants, data.rules)
	writeJSON(w, http.StatusOK, map[string]any{"policy": p, "simulation": sim})
}

func (a *API) evaluateAll(w http.ResponseWriter, r *http.Request) {
	in, err := a.loadEvaluationInputs(r)
	if err != nil {
		a.fail(w, err)
		return
	}
	start := time.Now()
	res := evaluation.Batch(in.identities, in.policies, in.grants, in.rules, in.records)
	writeJSON(w, http.StatusOK, map[string]any{
		"evaluation": res, "evaluatedAt": start.UTC(), "durationMicros": time.Since(start).Microseconds(),
	})
}

func (a *API) listSoDRules(w http.ResponseWriter, r *http.Request) {
	respond(a, w, http.StatusOK)(a.store.ListSoDRules(r.Context()))
}

func (a *API) createSoDRule(w http.ResponseWriter, r *http.Request) {
	var in access.SoDRule
	if !a.decode(w, r, &in) {
		return
	}
	in.ID = ""
	in.Name, in.EntitlementA, in.EntitlementB = strings.TrimSpace(in.Name), strings.TrimSpace(in.EntitlementA), strings.TrimSpace(in.EntitlementB)
	if err := in.Validate(); err != nil {
		a.fail(w, err)
		return
	}
	created, err := a.store.CreateSoDRule(r.Context(), in)
	if err == nil {
		err = a.audit(r, "sod_rule.created", "sod_rule", created.ID, created)
	}
	respond(a, w, http.StatusCreated)(created, err)
}

func (a *API) provisionAll(w http.ResponseWriter, r *http.Request) {
	respond(a, w, http.StatusOK)(a.provisioning.ProvisionAll(r.Context(), actor(r)))
}

type evaluationInputs struct {
	identities []identity.Identity
	policies   []policy.Policy
	grants     []access.Grant
	rules      []access.SoDRule
	records    []evaluation.Record
}

func (a *API) loadEvaluationInputs(r *http.Request) (evaluationInputs, error) {
	ctx := r.Context()
	var in evaluationInputs
	var err error
	if in.identities, err = a.store.ListIdentities(ctx); err != nil {
		return in, err
	}
	if in.policies, err = a.store.ListPolicies(ctx); err != nil {
		return in, err
	}
	if in.grants, err = a.store.ListGrants(ctx); err != nil {
		return in, err
	}
	if in.rules, err = a.store.ListSoDRules(ctx); err != nil {
		return in, err
	}
	accounts, err := a.store.ListAccounts(ctx, "")
	if err != nil {
		return in, err
	}
	for _, acc := range accounts {
		in.records = append(in.records, evaluation.Record{
			IdentityID: acc.IdentityID, ApplicationID: acc.ApplicationID, Active: acc.Active, Entitlements: acc.Entitlements,
		})
	}
	return in, nil
}

func (a *API) listApplications(w http.ResponseWriter, r *http.Request) {
	respond(a, w, http.StatusOK)(a.store.ListApplications(r.Context()))
}

func (a *API) createApplication(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name       string `json:"name"`
		Type       string `json:"type"`
		BaseURL    string `json:"baseUrl"`
		ConsoleURL string `json:"consoleUrl"`
		Enabled    *bool  `json:"enabled"`
	}
	if !a.decode(w, r, &in) {
		return
	}
	app := access.Application{Name: strings.TrimSpace(in.Name), Type: in.Type, BaseURL: strings.TrimSpace(in.BaseURL), ConsoleURL: strings.TrimSpace(in.ConsoleURL), Enabled: in.Enabled == nil || *in.Enabled}
	if app.Type == "" {
		app.Type = "scim"
	}
	if err := app.Validate(); err != nil {
		a.fail(w, err)
		return
	}
	created, err := a.store.CreateApplication(r.Context(), app)
	if err == nil {
		err = a.audit(r, "application.created", "application", created.ID, created)
	}
	respond(a, w, http.StatusCreated)(created, err)
}

func (a *API) applicationStatus(w http.ResponseWriter, r *http.Request) {
	app, err := a.store.GetApplication(r.Context(), r.PathValue("id"))
	if err != nil {
		a.fail(w, err)
		return
	}
	status := struct {
		OK        bool      `json:"ok"`
		Error     string    `json:"error,omitempty"`
		CheckedAt time.Time `json:"checkedAt"`
	}{OK: true, CheckedAt: time.Now().UTC()}
	if err := a.provisioning.CheckConnection(r.Context(), app); err != nil {
		status.OK, status.Error = false, err.Error()
	}
	writeJSON(w, http.StatusOK, status)
}

// --- accounts, operations, audit ---

func (a *API) listAccounts(w http.ResponseWriter, r *http.Request) {
	respond(a, w, http.StatusOK)(a.store.ListAccounts(r.Context(), r.URL.Query().Get("identityId")))
}

func (a *API) listOperations(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	respond(a, w, http.StatusOK)(a.store.ListOperations(r.Context(), provisioning.OperationQuery{
		IdentityID: q.Get("identityId"), Status: provisioning.Status(q.Get("status")), Limit: atoi(q.Get("limit")),
	}))
}

func (a *API) retry(w http.ResponseWriter, r *http.Request) {
	respond(a, w, http.StatusOK)(a.provisioning.Retry(r.Context(), actor(r), r.PathValue("id")))
}

func (a *API) listAudit(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	respond(a, w, http.StatusOK)(a.store.ListAudit(r.Context(), audit.Query{
		EntityType: q.Get("entityType"), EntityID: q.Get("entityId"), Limit: atoi(q.Get("limit")),
	}))
}

func (a *API) listOutbox(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	events, err := a.store.ListEvents(r.Context(), q.Get("status"), atoi(q.Get("limit")))
	if err != nil {
		a.fail(w, err)
		return
	}
	counts, err := a.store.EventCounts(r.Context())
	if err != nil {
		a.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"autoProvision": a.AutoProvision, "counts": counts, "events": events})
}

// --- helpers ---

type errorBody struct {
	Error  string            `json:"error"`
	Fields map[string]string `json:"fields,omitempty"`
}

// respond returns a function taking a (value, error) pair, so handlers can
// write respond(a, w, status)(service.Call(...)).
func respond(a *API, w http.ResponseWriter, status int) func(any, error) {
	return func(v any, err error) {
		if err != nil {
			a.fail(w, err)
			return
		}
		writeJSON(w, status, v)
	}
}

func (a *API) fail(w http.ResponseWriter, err error) {
	var v apperr.Validation
	switch {
	case errors.As(err, &v):
		writeJSON(w, http.StatusBadRequest, errorBody{Error: "validation failed", Fields: v})
	case errors.Is(err, apperr.ErrNotFound):
		writeJSON(w, http.StatusNotFound, errorBody{Error: err.Error()})
	case errors.Is(err, apperr.ErrConflict):
		writeJSON(w, http.StatusConflict, errorBody{Error: err.Error()})
	case errors.Is(err, apperr.ErrUnavailable):
		a.log.Warn("dependency unavailable", "err", err)
		writeJSON(w, http.StatusServiceUnavailable, errorBody{Error: err.Error()})
	default:
		a.log.Error("request failed", "err", err)
		writeJSON(w, http.StatusInternalServerError, errorBody{Error: "internal error"})
	}
}

func (a *API) decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(v); err != nil {
		writeJSON(w, http.StatusBadRequest, errorBody{Error: "invalid JSON body: " + err.Error()})
		return false
	}
	return true
}

func (a *API) audit(r *http.Request, action, entityType, entityID string, details any) error {
	return a.store.RecordAudit(r.Context(), audit.Event{
		Actor: actor(r), Action: action, EntityType: entityType, EntityID: entityID, Details: audit.Details(details),
	})
}

func actor(r *http.Request) string {
	if v := strings.TrimSpace(r.Header.Get("X-Actor")); v != "" && len(v) <= 64 {
		return v
	}
	return DefaultActor
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func atoi(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

// Metric names recorded by LogRequests.
const (
	MetricHTTPRequests = "surfspot_http_requests_total"
	MetricHTTPDuration = "surfspot_http_request_duration_seconds"
)

// RegisterMetrics registers the HTTP metrics on reg.
func RegisterMetrics(reg *obs.Registry) {
	reg.Counter(MetricHTTPRequests, "HTTP requests by method, route pattern and status.", "method", "route", "status")
	reg.Histogram(MetricHTTPDuration, "HTTP request latency by route pattern.", obs.DefaultBuckets, "route")
}

// LogRequests assigns each request an ID (keeping a valid inbound
// X-Request-ID), echoes it in the response, puts it in the context for
// outbound calls, logs the request, and records HTTP metrics (labelled by
// route pattern, not raw path, to keep cardinality bounded).
func LogRequests(log *slog.Logger, metrics *obs.Registry, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		id := obs.IncomingRequestID(r)
		w.Header().Set(obs.RequestIDHeader, id)
		r = r.WithContext(obs.WithRequestID(r.Context(), id))
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		route := r.Pattern
		if route == "" {
			route = "unmatched"
		}
		metrics.Inc(MetricHTTPRequests, r.Method, route, strconv.Itoa(rec.status))
		metrics.Since(MetricHTTPDuration, start, route)
		log.Info("http", "request_id", id, "method", r.Method, "path", r.URL.Path, "status", rec.status, "duration", time.Since(start).Round(time.Microsecond))
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (s *statusRecorder) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}
