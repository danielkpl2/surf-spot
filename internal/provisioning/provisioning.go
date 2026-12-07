// Package provisioning reconciles desired access against the actual state of
// target applications, read live through connectors, and records every
// operation so failures are visible and retryable.
package provisioning

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/danielkpl2/surf-spot/internal/access"
	"github.com/danielkpl2/surf-spot/internal/apperr"
	"github.com/danielkpl2/surf-spot/internal/audit"
	"github.com/danielkpl2/surf-spot/internal/connector"
	"github.com/danielkpl2/surf-spot/internal/identity"
	"github.com/danielkpl2/surf-spot/internal/obs"
	"github.com/danielkpl2/surf-spot/internal/policy"
)

type OpType string

const (
	OpReconcile  OpType = "reconcile" // still locating the target account
	OpCreate     OpType = "create"
	OpUpdate     OpType = "update"
	OpDeactivate OpType = "deactivate"
	OpNoop       OpType = "noop"
)

type Status string

const (
	StatusPending    Status = "pending"
	StatusSucceeded  Status = "succeeded"
	StatusFailed     Status = "failed"
	StatusSuperseded Status = "superseded"
	// StatusBlocked: desired access violates a separation-of-duties rule, so
	// the target was not changed.
	StatusBlocked Status = "blocked"
)

type Operation struct {
	ID             string          `json:"id"`
	IdentityID     string          `json:"identityId"`
	ApplicationID  string          `json:"applicationId"`
	Operation      OpType          `json:"operation"`
	Status         Status          `json:"status"`
	AttemptCount   int             `json:"attemptCount"`
	RetryOf        string          `json:"retryOf,omitempty"`
	RequestSummary json.RawMessage `json:"requestSummary"`
	ErrorMessage   string          `json:"errorMessage,omitempty"`
	CreatedAt      time.Time       `json:"createdAt"`
	CompletedAt    *time.Time      `json:"completedAt,omitempty"`
}

// Account is the platform's cached record of a target account: the last state
// observed after a successful operation. It is not the source of truth.
type Account struct {
	ID              string    `json:"id"`
	IdentityID      string    `json:"identityId"`
	ApplicationID   string    `json:"applicationId"`
	TargetAccountID string    `json:"targetAccountId"`
	TargetUserName  string    `json:"targetUserName"`
	Active          bool      `json:"active"`
	Entitlements    []string  `json:"entitlements"`
	LastSyncedAt    time.Time `json:"lastSyncedAt"`
}

type OperationQuery struct {
	IdentityID string
	Status     Status
	Limit      int
}

type Store interface {
	GetIdentity(ctx context.Context, id string) (identity.Identity, error)
	ListIdentities(ctx context.Context) ([]identity.Identity, error)
	ListOwnedIdentities(ctx context.Context, ownerID string) ([]identity.Identity, error)
	ListPolicies(ctx context.Context) ([]policy.Policy, error)
	ListGrants(ctx context.Context) ([]access.Grant, error)
	ListApplications(ctx context.Context) ([]access.Application, error)
	ListSoDRules(ctx context.Context) ([]access.SoDRule, error)
	ListAccounts(ctx context.Context, identityID string) ([]Account, error)
	UpsertAccount(ctx context.Context, a Account) error
	CreateOperation(ctx context.Context, op Operation) (Operation, error)
	FinishOperation(ctx context.Context, op Operation) error
	GetOperation(ctx context.Context, id string) (Operation, error)
	// SupersedeFailed marks the failed operation id as superseded, returning
	// apperr.ErrConflict if it is not (or no longer) failed.
	SupersedeFailed(ctx context.Context, id string) error
	// SupersedeEarlierFailures marks failed operations for the pair created
	// before op as superseded.
	SupersedeEarlierFailures(ctx context.Context, op Operation) error
	audit.Recorder
}

// ConnectorFor returns the connector for an application.
type ConnectorFor func(access.Application) (connector.Connector, error)

// MetricOperations counts finished provisioning operations.
const MetricOperations = "surfspot_provisioning_operations_total"

func RegisterMetrics(reg *obs.Registry) {
	reg.Counter(MetricOperations, "Provisioning operations by operation type and final status.", "operation", "status")
}

// Decider makes policy decisions: in-process by default (LocalDecider), or
// a remote policy decision service (internal/pdp).
type Decider interface {
	Decide(ctx context.Context, cat access.Catalog, idents []identity.Identity) ([]access.Decision, error)
}

// LocalDecider evaluates policies in-process.
type LocalDecider struct{}

func (LocalDecider) Decide(_ context.Context, cat access.Catalog, idents []identity.Identity) ([]access.Decision, error) {
	return access.Decide(cat, idents), nil
}

type Service struct {
	// Metrics, if set, records operation outcomes.
	Metrics *obs.Registry
	// Decider makes policy decisions; NewService sets LocalDecider.
	Decider Decider

	store     Store
	connectFn ConnectorFor
	// mu serialises reconciliation so concurrent requests cannot race to
	// create the same account. Adequate for a single-process demo.
	mu sync.Mutex
}

func NewService(store Store, connectFn ConnectorFor) *Service {
	return &Service{store: store, connectFn: connectFn, Decider: LocalDecider{}}
}

// Result summarises one provisioning run for an identity.
type Result struct {
	IdentityID string      `json:"identityId"`
	Roles      []string    `json:"roles"`
	Operations []Operation `json:"operations"`
}

// Provision reconciles every enabled application where the identity has
// desired access or a recorded account. Target failures are recorded on the
// returned operations, not returned as errors.
func (s *Service) Provision(ctx context.Context, actor, identityID string) (Result, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, err := s.load(ctx, identityID)
	if err != nil {
		return Result{}, err
	}
	res, err := s.provisionState(ctx, actor, st)
	if err != nil || st.ident.Kind == identity.KindAgent || st.ident.Kind == identity.KindService {
		return res, err
	}
	// Cascade to the non-human identities this person owns: their access
	// depends on the owner's status.
	owned, err := s.store.ListOwnedIdentities(ctx, identityID)
	if err != nil {
		return res, err
	}
	for _, o := range owned {
		ost, err := s.load(ctx, o.ID)
		if err != nil {
			return res, err
		}
		ores, err := s.provisionState(ctx, actor, ost)
		res.Operations = append(res.Operations, ores.Operations...)
		if err != nil {
			return res, err
		}
	}
	return res, nil
}

func (s *Service) provisionState(ctx context.Context, actor string, st *state) (Result, error) {
	res := Result{IdentityID: st.ident.ID, Roles: st.roles, Operations: []Operation{}}
	for _, app := range st.candidates() {
		op, err := s.reconcile(ctx, actor, st, app, "", 1)
		if err != nil {
			return res, err
		}
		res.Operations = append(res.Operations, op)
	}
	return res, nil
}

// BatchResult summarises reconciling every identity.
type BatchResult struct {
	Identities int            `json:"identities"`
	Counts     map[OpType]int `json:"counts"`
	Failed     int            `json:"failed"`
	// Results lists identities where something other than a noop happened.
	Results []Result `json:"results"`
}

// ProvisionAll reconciles every identity, loading the policy catalog once.
func (s *Service) ProvisionAll(ctx context.Context, actor string) (BatchResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cat, err := s.loadCatalog(ctx)
	if err != nil {
		return BatchResult{}, err
	}
	idents, err := s.store.ListIdentities(ctx)
	if err != nil {
		return BatchResult{}, err
	}
	links, err := s.store.ListAccounts(ctx, "")
	if err != nil {
		return BatchResult{}, err
	}
	byIdentity := map[string][]Account{}
	for _, l := range links {
		byIdentity[l.IdentityID] = append(byIdentity[l.IdentityID], l)
	}
	byID := map[string]*identity.Identity{}
	for i := range idents {
		byID[idents[i].ID] = &idents[i]
	}
	inputs := make([]stateInput, len(idents))
	for i, ident := range idents {
		inputs[i] = stateInput{ident: ident, owner: byID[ident.OwnerID], links: byIdentity[ident.ID]}
	}
	sts, err := s.states(ctx, cat, inputs) // one policy-engine call for everyone
	if err != nil {
		return BatchResult{}, err
	}
	out := BatchResult{Identities: len(idents), Counts: map[OpType]int{}, Results: []Result{}}
	for _, st := range sts {
		res, err := s.provisionState(ctx, actor, st)
		if err != nil {
			return out, err
		}
		changed := false
		for _, op := range res.Operations {
			out.Counts[op.Operation]++
			if op.Status == StatusFailed {
				out.Failed++
			}
			changed = changed || op.Operation != OpNoop || op.Status == StatusFailed
		}
		if changed {
			out.Results = append(out.Results, res)
		}
	}
	err = s.store.RecordAudit(ctx, audit.Event{
		Actor: actor, Action: "provisioning.batch_run", EntityType: "system", EntityID: "all-identities",
		Details: audit.Details(map[string]any{"identities": out.Identities, "counts": out.Counts, "failed": out.Failed}),
	})
	return out, err
}

// Retry supersedes a failed operation and reconciles the same
// identity/application pair against the *current* desired state. It does not
// replay the original request.
func (s *Service) Retry(ctx context.Context, actor, operationID string) (Operation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	failed, err := s.store.GetOperation(ctx, operationID)
	if err != nil {
		return Operation{}, err
	}
	if failed.Status != StatusFailed {
		return Operation{}, fmt.Errorf("%w: only failed operations can be retried (status is %s)", apperr.ErrConflict, failed.Status)
	}
	st, err := s.load(ctx, failed.IdentityID)
	if err != nil {
		return Operation{}, err
	}
	app, ok := st.apps[failed.ApplicationID]
	if !ok {
		return Operation{}, fmt.Errorf("%w: application %s", apperr.ErrNotFound, failed.ApplicationID)
	}
	if err := s.store.SupersedeFailed(ctx, failed.ID); err != nil {
		return Operation{}, err
	}
	if err := s.store.RecordAudit(ctx, audit.Event{
		Actor: actor, Action: "provisioning.retry_requested", EntityType: "operation", EntityID: failed.ID,
		Details: audit.Details(map[string]string{"identityId": failed.IdentityID, "applicationId": failed.ApplicationID}),
	}); err != nil {
		return Operation{}, err
	}
	return s.reconcile(ctx, actor, st, app, failed.ID, failed.AttemptCount+1)
}

// AppAccess compares desired and actual state for one application.
type AppAccess struct {
	Application access.Application `json:"application"`
	// Desired is nil when the identity should have no active account.
	Desired       *access.Desired    `json:"desired"`
	Actual        *connector.Account `json:"actual"`
	ActualError   string             `json:"actualError,omitempty"`
	Record        *Account           `json:"record"`
	Violations    []access.Violation `json:"violations"`
	PendingAction OpType             `json:"pendingAction,omitempty"`
	InSync        bool               `json:"inSync"`
}

type AccessView struct {
	Identity     identity.Identity `json:"identity"`
	Roles        []string          `json:"roles"`
	Applications []AppAccess       `json:"applications"`
}

// Access reports desired vs actual state per application without changing
// anything. Actual state is read live from each target.
func (s *Service) Access(ctx context.Context, identityID string) (AccessView, error) {
	st, err := s.load(ctx, identityID)
	if err != nil {
		return AccessView{}, err
	}
	view := AccessView{Identity: st.ident, Roles: st.roles, Applications: []AppAccess{}}
	for _, app := range st.candidates() {
		aa := AppAccess{Application: app, Violations: nonNilViolations(access.ViolationsFor(st.violations, app.ID))}
		if d, ok := st.desired[app.ID]; ok {
			aa.Desired = &d
		}
		if rec, ok := st.links[app.ID]; ok {
			aa.Record = &rec
		}
		actual, found, err := s.locate(ctx, app, st.ident.ID, aa.Record)
		if err != nil {
			aa.ActualError = err.Error()
		} else {
			if found {
				aa.Actual = &actual
			}
			p := decide(st.ident, aa.Desired, actual, found)
			aa.PendingAction, aa.InSync = p.op, p.op == OpNoop
		}
		view.Applications = append(view.Applications, aa)
	}
	return view, nil
}

// CheckConnection verifies the application's target is reachable and accepts
// our credentials, using a lookup that is expected to find nothing.
func (s *Service) CheckConnection(ctx context.Context, app access.Application) error {
	conn, err := s.connectFn(app)
	if err != nil {
		return err
	}
	_, err = conn.FindUserByExternalID(ctx, "surfspot-connection-check")
	if errors.Is(err, connector.ErrNotFound) {
		return nil
	}
	return err
}

type state struct {
	ident      identity.Identity
	violations []access.Violation
	roles      []string
	desired    map[string]access.Desired
	apps       map[string]access.Application
	links      map[string]Account
}

// catalog is the policy configuration shared by every identity in a run.
type catalog struct {
	cat  access.Catalog
	apps map[string]access.Application
}

func (s *Service) loadCatalog(ctx context.Context) (*catalog, error) {
	policies, err := s.store.ListPolicies(ctx)
	if err != nil {
		return nil, err
	}
	grants, err := s.store.ListGrants(ctx)
	if err != nil {
		return nil, err
	}
	apps, err := s.store.ListApplications(ctx)
	if err != nil {
		return nil, err
	}
	rules, err := s.store.ListSoDRules(ctx)
	if err != nil {
		return nil, err
	}
	c := &catalog{cat: access.Catalog{Policies: policies, Grants: grants, Rules: rules}, apps: map[string]access.Application{}}
	for _, a := range apps {
		c.apps[a.ID] = a
	}
	return c, nil
}

type stateInput struct {
	ident identity.Identity
	owner *identity.Identity
	links []Account
}

// states asks the Decider for every input in one call. A non-human identity
// is evaluated as inactive unless its owner is active (identity.Effective).
func (s *Service) states(ctx context.Context, c *catalog, inputs []stateInput) ([]*state, error) {
	effective := make([]identity.Identity, len(inputs))
	for i, in := range inputs {
		effective[i] = identity.Effective(in.ident, in.owner)
	}
	decisions, err := s.Decider.Decide(ctx, c.cat, effective)
	if err != nil {
		return nil, err
	}
	if len(decisions) != len(inputs) {
		return nil, fmt.Errorf("%w: policy engine returned %d decisions for %d identities", apperr.ErrUnavailable, len(decisions), len(inputs))
	}
	out := make([]*state, len(inputs))
	for i, in := range inputs {
		d := decisions[i]
		if d.IdentityID != in.ident.ID {
			return nil, fmt.Errorf("%w: policy engine decision order mismatch", apperr.ErrUnavailable)
		}
		if d.Desired == nil {
			d.Desired = map[string]access.Desired{}
		}
		st := &state{ident: in.ident, apps: c.apps, links: map[string]Account{}, roles: d.Roles, desired: d.Desired, violations: d.Violations}
		for _, l := range in.links {
			st.links[l.ApplicationID] = l
		}
		out[i] = st
	}
	return out, nil
}

func (s *Service) load(ctx context.Context, identityID string) (*state, error) {
	ident, err := s.store.GetIdentity(ctx, identityID)
	if err != nil {
		return nil, err
	}
	cat, err := s.loadCatalog(ctx)
	if err != nil {
		return nil, err
	}
	links, err := s.store.ListAccounts(ctx, identityID)
	if err != nil {
		return nil, err
	}
	var owner *identity.Identity
	if ident.OwnerID != "" {
		o, err := s.store.GetIdentity(ctx, ident.OwnerID)
		if err != nil && !errors.Is(err, apperr.ErrNotFound) {
			return nil, err
		}
		if err == nil {
			owner = &o
		}
	}
	sts, err := s.states(ctx, cat, []stateInput{{ident: ident, owner: owner, links: links}})
	if err != nil {
		return nil, err
	}
	return sts[0], nil
}

// candidates are enabled applications where the identity has desired access
// or a recorded account, sorted by name.
func (st *state) candidates() []access.Application {
	var out []access.Application
	for id, app := range st.apps {
		_, want := st.desired[id]
		_, linked := st.links[id]
		if app.Enabled && (want || linked) {
			out = append(out, app)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

type plan struct {
	op      OpType
	create  *connector.Account
	changes *connector.Changes
}

// decide compares desired with actual and picks the single action needed.
// Deactivation only flips active; entitlements are left as they were.
func decide(ident identity.Identity, desired *access.Desired, actual connector.Account, found bool) plan {
	switch {
	case !found && desired == nil:
		return plan{op: OpNoop}
	case !found:
		return plan{op: OpCreate, create: &connector.Account{
			ExternalID: ident.ID, UserName: ident.UserName, GivenName: ident.GivenName, FamilyName: ident.FamilyName,
			Email: ident.Email, Title: ident.JobTitle, Active: true, Entitlements: desired.Entitlements,
		}}
	case desired == nil:
		if actual.Active {
			return plan{op: OpDeactivate, changes: &connector.Changes{Active: ptr(false)}}
		}
		return plan{op: OpNoop}
	}
	var c connector.Changes
	set := func(dst **string, have, want string) {
		if have != want {
			*dst = ptr(want)
		}
	}
	set(&c.UserName, actual.UserName, ident.UserName)
	set(&c.GivenName, actual.GivenName, ident.GivenName)
	set(&c.FamilyName, actual.FamilyName, ident.FamilyName)
	set(&c.Email, actual.Email, ident.Email)
	set(&c.Title, actual.Title, ident.JobTitle)
	if !actual.Active {
		c.Active = ptr(true)
	}
	if !sameSet(actual.Entitlements, desired.Entitlements) {
		c.Entitlements = ptr(slices.Clone(desired.Entitlements))
	}
	if c.Empty() {
		return plan{op: OpNoop}
	}
	return plan{op: OpUpdate, changes: &c}
}

// locate finds the target account by stored target ID, falling back to the
// identity's externalId (which is the platform identity ID).
func (s *Service) locate(ctx context.Context, app access.Application, identityID string, rec *Account) (connector.Account, bool, error) {
	conn, err := s.connectFn(app)
	if err != nil {
		return connector.Account{}, false, err
	}
	return locateWith(ctx, conn, identityID, rec)
}

func locateWith(ctx context.Context, conn connector.Connector, identityID string, rec *Account) (connector.Account, bool, error) {
	if rec != nil && rec.TargetAccountID != "" {
		a, err := conn.GetUser(ctx, rec.TargetAccountID)
		if err == nil && a.ExternalID == identityID {
			return a, true, nil
		}
		if err != nil && !errors.Is(err, connector.ErrNotFound) {
			return connector.Account{}, false, err
		}
	}
	a, err := conn.FindUserByExternalID(ctx, identityID)
	if errors.Is(err, connector.ErrNotFound) {
		return connector.Account{}, false, nil
	}
	return a, err == nil, err
}

type summary struct {
	Desired *access.Desired    `json:"desired"`
	Create  *connector.Account `json:"create,omitempty"`
	Changes *connector.Changes `json:"changes,omitempty"`
}

// reconcile handles one identity/application pair. The returned error is
// only for platform (storage) failures; target failures are recorded on the
// operation.
func (s *Service) reconcile(ctx context.Context, actor string, st *state, app access.Application, retryOf string, attempt int) (Operation, error) {
	var desired *access.Desired
	if d, ok := st.desired[app.ID]; ok {
		desired = &d
	}
	var rec *Account
	if l, ok := st.links[app.ID]; ok {
		rec = &l
	}
	op, err := s.store.CreateOperation(ctx, Operation{
		IdentityID: st.ident.ID, ApplicationID: app.ID, Operation: OpReconcile, Status: StatusPending,
		AttemptCount: attempt, RetryOf: retryOf, RequestSummary: audit.Details(summary{Desired: desired}),
	})
	if err != nil {
		return op, err
	}

	if vs := access.ViolationsFor(st.violations, app.ID); len(vs) > 0 {
		return s.block(ctx, actor, st, app, op, vs)
	}
	result, targetErr := s.execute(ctx, app, st.ident, desired, rec, &op)
	now := time.Now()
	op.CompletedAt = &now
	if targetErr != nil {
		op.Status, op.ErrorMessage = StatusFailed, targetErr.Error()
	} else {
		op.Status = StatusSucceeded
		if result != nil {
			acct := Account{
				IdentityID: st.ident.ID, ApplicationID: app.ID, TargetAccountID: result.TargetID,
				TargetUserName: result.UserName, Active: result.Active, Entitlements: result.Entitlements, LastSyncedAt: now,
			}
			if err := s.store.UpsertAccount(ctx, acct); err != nil {
				return op, err
			}
			st.links[app.ID] = acct
		}
	}
	if err := s.store.FinishOperation(ctx, op); err != nil {
		return op, err
	}
	s.Metrics.Inc(MetricOperations, string(op.Operation), string(op.Status))
	if op.Status == StatusSucceeded {
		if err := s.store.SupersedeEarlierFailures(ctx, op); err != nil {
			return op, err
		}
	}
	if op.Operation == OpNoop && op.Status == StatusSucceeded {
		return op, nil
	}
	err = s.store.RecordAudit(ctx, audit.Event{
		Actor: actor, Action: "provisioning." + string(op.Status), EntityType: "identity", EntityID: st.ident.ID,
		Details: audit.Details(map[string]any{
			"operationId": op.ID, "operation": op.Operation, "applicationId": app.ID, "application": app.Name,
			"attempt": op.AttemptCount, "retryOf": op.RetryOf, "error": op.ErrorMessage,
		}),
	})
	return op, err
}

// block records that provisioning was refused because desired access breaks
// separation-of-duties rules. The target is not contacted: existing access is
// left as it is until the conflict is resolved.
func (s *Service) block(ctx context.Context, actor string, st *state, app access.Application, op Operation, vs []access.Violation) (Operation, error) {
	now := time.Now()
	op.Status, op.CompletedAt = StatusBlocked, &now
	names := make([]string, len(vs))
	for i, v := range vs {
		names[i] = fmt.Sprintf("%q (%s + %s)", v.RuleName, v.Entitlements[0], v.Entitlements[1])
	}
	op.ErrorMessage = "blocked by separation-of-duties rule " + strings.Join(names, ", ")
	if err := s.store.FinishOperation(ctx, op); err != nil {
		return op, err
	}
	s.Metrics.Inc(MetricOperations, string(op.Operation), string(op.Status))
	err := s.store.RecordAudit(ctx, audit.Event{
		Actor: actor, Action: "provisioning.blocked", EntityType: "identity", EntityID: st.ident.ID,
		Details: audit.Details(map[string]any{"operationId": op.ID, "applicationId": app.ID, "application": app.Name, "violations": vs}),
	})
	return op, err
}

func nonNilViolations(vs []access.Violation) []access.Violation {
	if vs == nil {
		return []access.Violation{}
	}
	return vs
}

// execute locates the target account, decides the action, and applies it,
// updating op.Operation and op.RequestSummary as it goes. It returns the
// resulting target account (nil if none exists).
func (s *Service) execute(ctx context.Context, app access.Application, ident identity.Identity, desired *access.Desired, rec *Account, op *Operation) (*connector.Account, error) {
	conn, err := s.connectFn(app)
	if err != nil {
		return nil, err
	}
	actual, found, err := locateWith(ctx, conn, ident.ID, rec)
	if err != nil {
		return nil, err
	}
	for conflictRetried := false; ; conflictRetried = true {
		p := decide(ident, desired, actual, found)
		op.Operation = p.op
		op.RequestSummary = audit.Details(summary{Desired: desired, Create: p.create, Changes: p.changes})
		var out connector.Account
		switch p.op {
		case OpNoop:
			if !found {
				return nil, nil
			}
			return &actual, nil
		case OpCreate:
			out, err = conn.CreateUser(ctx, *p.create)
			if errors.Is(err, connector.ErrConflict) && !conflictRetried {
				// Someone created it since we looked: adopt it and diff again.
				if actual, err = conn.FindUserByExternalID(ctx, ident.ID); err != nil {
					return nil, err
				}
				found = true
				continue
			}
		default:
			out, err = conn.UpdateUser(ctx, actual.TargetID, *p.changes)
		}
		if err != nil {
			return nil, err
		}
		return &out, nil
	}
}

func sameSet(a, b []string) bool {
	x, y := slices.Clone(a), slices.Clone(b)
	slices.Sort(x)
	slices.Sort(y)
	return slices.Equal(slices.Compact(x), slices.Compact(y))
}

func ptr[T any](v T) *T { return &v }
