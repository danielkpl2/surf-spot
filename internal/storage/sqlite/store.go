package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/danielkpl2/surf-spot/internal/access"
	"github.com/danielkpl2/surf-spot/internal/apperr"
	"github.com/danielkpl2/surf-spot/internal/audit"
	"github.com/danielkpl2/surf-spot/internal/identity"
	"github.com/danielkpl2/surf-spot/internal/policy"
	"github.com/danielkpl2/surf-spot/internal/provisioning"
)

// Store is the platform's data-access layer.
type Store struct {
	db *sql.DB
}

func NewStore(db *sql.DB) *Store { return &Store{db: db} }

var (
	_ identity.Store     = (*Store)(nil)
	_ provisioning.Store = (*Store)(nil)
)

type scanner interface{ Scan(...any) error }

func notFound(err error, what, id string) error {
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("%w: %s %s", apperr.ErrNotFound, what, id)
	}
	return err
}

func conflict(err error, what string) error {
	if isUniqueViolation(err) {
		return fmt.Errorf("%w: %s already exists", apperr.ErrConflict, what)
	}
	return err
}

func queryAll[T any](ctx context.Context, db *sql.DB, scan func(scanner) (T, error), q string, args ...any) ([]T, error) {
	rows, err := db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []T{}
	for rows.Next() {
		v, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// --- identities ---

const identityColumns = `id, COALESCE(external_id, ''), user_name, given_name, family_name, email, department, job_title, employment_status, kind, COALESCE(owner_id, ''), created_at, updated_at`

func scanIdentity(r scanner) (identity.Identity, error) {
	var i identity.Identity
	var created, updated string
	err := r.Scan(&i.ID, &i.ExternalID, &i.UserName, &i.GivenName, &i.FamilyName, &i.Email, &i.Department, &i.JobTitle, &i.EmploymentStatus, &i.Kind, &i.OwnerID, &created, &updated)
	i.CreatedAt, i.UpdatedAt = ParseTime(created), ParseTime(updated)
	return i, err
}

func (s *Store) CreateIdentity(ctx context.Context, i identity.Identity) (identity.Identity, error) {
	now := time.Now().UTC()
	if i.ID == "" {
		i.ID = NewID("idn")
	}
	i.CreatedAt, i.UpdatedAt = now, now
	if i.Kind == "" {
		i.Kind = identity.KindHuman
	}
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO identities (id, external_id, user_name, given_name, family_name, email, department, job_title, employment_status, kind, owner_id, created_at, updated_at)
		VALUES (?, NULLIF(?, ''), ?, ?, ?, ?, ?, ?, ?, ?, NULLIF(?, ''), ?, ?)`,
			i.ID, i.ExternalID, i.UserName, i.GivenName, i.FamilyName, i.Email, i.Department, i.JobTitle, i.EmploymentStatus, i.Kind, i.OwnerID, FormatTime(now), FormatTime(now)); err != nil {
			return err
		}
		return enqueue(ctx, tx, eventIdentityChanged, i.ID)
	})
	return i, conflict(err, "identity with this userName or externalId")
}

func (s *Store) UpdateIdentity(ctx context.Context, i identity.Identity) (identity.Identity, error) {
	i.UpdatedAt = time.Now().UTC()
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE identities SET external_id = NULLIF(?, ''), user_name = ?, given_name = ?, family_name = ?, email = ?, department = ?, job_title = ?, employment_status = ?, kind = ?, owner_id = NULLIF(?, ''), updated_at = ? WHERE id = ?`,
			i.ExternalID, i.UserName, i.GivenName, i.FamilyName, i.Email, i.Department, i.JobTitle, i.EmploymentStatus, i.Kind, i.OwnerID, FormatTime(i.UpdatedAt), i.ID)
		if err != nil {
			return conflict(err, "identity with this userName or externalId")
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return notFound(sql.ErrNoRows, "identity", i.ID)
		}
		return enqueue(ctx, tx, eventIdentityChanged, i.ID)
	})
	return i, err
}

func (s *Store) GetIdentity(ctx context.Context, id string) (identity.Identity, error) {
	i, err := scanIdentity(s.db.QueryRowContext(ctx, `SELECT `+identityColumns+` FROM identities WHERE id = ?`, id))
	return i, notFound(err, "identity", id)
}

// ListOwnedIdentities returns the non-human identities owned by ownerID.
func (s *Store) ListOwnedIdentities(ctx context.Context, ownerID string) ([]identity.Identity, error) {
	return queryAll(ctx, s.db, scanIdentity, `SELECT `+identityColumns+` FROM identities WHERE owner_id = ? ORDER BY given_name, id`, ownerID)
}

func (s *Store) ListIdentities(ctx context.Context) ([]identity.Identity, error) {
	return queryAll(ctx, s.db, scanIdentity, `SELECT `+identityColumns+` FROM identities ORDER BY family_name, given_name, id`)
}

// --- applications ---

const applicationColumns = `id, name, type, base_url, console_url, enabled, created_at, updated_at`

func scanApplication(r scanner) (access.Application, error) {
	var a access.Application
	var created, updated string
	err := r.Scan(&a.ID, &a.Name, &a.Type, &a.BaseURL, &a.ConsoleURL, &a.Enabled, &created, &updated)
	a.CreatedAt, a.UpdatedAt = ParseTime(created), ParseTime(updated)
	return a, err
}

func (s *Store) CreateApplication(ctx context.Context, a access.Application) (access.Application, error) {
	now := time.Now().UTC()
	if a.ID == "" {
		a.ID = NewID("app")
	}
	a.CreatedAt, a.UpdatedAt = now, now
	_, err := s.db.ExecContext(ctx, `INSERT INTO applications (id, name, type, base_url, console_url, enabled, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		a.ID, a.Name, a.Type, a.BaseURL, a.ConsoleURL, a.Enabled, FormatTime(now), FormatTime(now))
	return a, conflict(err, "application with this name")
}

func (s *Store) GetApplication(ctx context.Context, id string) (access.Application, error) {
	a, err := scanApplication(s.db.QueryRowContext(ctx, `SELECT `+applicationColumns+` FROM applications WHERE id = ?`, id))
	return a, notFound(err, "application", id)
}

func (s *Store) ListApplications(ctx context.Context) ([]access.Application, error) {
	return queryAll(ctx, s.db, scanApplication, `SELECT `+applicationColumns+` FROM applications ORDER BY name`)
}

// --- roles and grants ---

// RoleWithGrants is a role plus the entitlements it grants.
type RoleWithGrants struct {
	policy.Role
	Grants []access.Grant `json:"grants"`
}

func (s *Store) CreateRole(ctx context.Context, r policy.Role, grants []access.Grant) (RoleWithGrants, error) {
	if r.ID == "" {
		r.ID = NewID("role")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return RoleWithGrants{}, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT INTO roles (id, name, description) VALUES (?, ?, ?)`, r.ID, r.Name, r.Description); err != nil {
		return RoleWithGrants{}, conflict(err, "role with this name")
	}
	for i := range grants {
		grants[i].RoleID = r.ID
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO role_entitlements (role_id, application_id, entitlement) VALUES (?, ?, ?)`,
			r.ID, grants[i].ApplicationID, grants[i].Entitlement); err != nil {
			if strings.Contains(err.Error(), "FOREIGN KEY") {
				return RoleWithGrants{}, apperr.Validation{"grants": "unknown applicationId " + grants[i].ApplicationID}
			}
			return RoleWithGrants{}, err
		}
	}
	if err := enqueue(ctx, tx, eventCatalogChanged, ""); err != nil {
		return RoleWithGrants{}, err
	}
	return RoleWithGrants{Role: r, Grants: grants}, tx.Commit()
}

func (s *Store) ListRoles(ctx context.Context) ([]RoleWithGrants, error) {
	roles, err := queryAll(ctx, s.db, func(r scanner) (RoleWithGrants, error) {
		var rg RoleWithGrants
		err := r.Scan(&rg.ID, &rg.Name, &rg.Description)
		rg.Grants = []access.Grant{}
		return rg, err
	}, `SELECT id, name, description FROM roles ORDER BY name`)
	if err != nil {
		return nil, err
	}
	grants, err := s.ListGrants(ctx)
	if err != nil {
		return nil, err
	}
	for i := range roles {
		for _, g := range grants {
			if g.RoleID == roles[i].ID {
				roles[i].Grants = append(roles[i].Grants, g)
			}
		}
	}
	return roles, nil
}

func (s *Store) ListGrants(ctx context.Context) ([]access.Grant, error) {
	return queryAll(ctx, s.db, func(r scanner) (access.Grant, error) {
		var g access.Grant
		return g, r.Scan(&g.RoleID, &g.ApplicationID, &g.Entitlement)
	}, `SELECT role_id, application_id, entitlement FROM role_entitlements ORDER BY role_id, application_id, entitlement`)
}

// --- policies ---

const policyColumns = `id, name, enabled, department, employment_status, kind, role_id, created_at, updated_at`

func scanPolicy(r scanner) (policy.Policy, error) {
	var p policy.Policy
	var created, updated string
	err := r.Scan(&p.ID, &p.Name, &p.Enabled, &p.Department, &p.EmploymentStatus, &p.Kind, &p.RoleID, &created, &updated)
	p.CreatedAt, p.UpdatedAt = ParseTime(created), ParseTime(updated)
	return p, err
}

func (s *Store) CreatePolicy(ctx context.Context, p policy.Policy) (policy.Policy, error) {
	now := time.Now().UTC()
	if p.ID == "" {
		p.ID = NewID("pol")
	}
	p.CreatedAt, p.UpdatedAt = now, now
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO policies (id, name, enabled, department, employment_status, kind, role_id, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			p.ID, p.Name, p.Enabled, p.Department, p.EmploymentStatus, p.Kind, p.RoleID, FormatTime(now), FormatTime(now)); err != nil {
			return err
		}
		return enqueue(ctx, tx, eventCatalogChanged, "")
	})
	return p, policyErr(err)
}

func (s *Store) UpdatePolicy(ctx context.Context, p policy.Policy) (policy.Policy, error) {
	p.UpdatedAt = time.Now().UTC()
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE policies SET name = ?, enabled = ?, department = ?, employment_status = ?, kind = ?, role_id = ?, updated_at = ? WHERE id = ?`,
			p.Name, p.Enabled, p.Department, p.EmploymentStatus, p.Kind, p.RoleID, FormatTime(p.UpdatedAt), p.ID)
		if err != nil {
			return policyErr(err)
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return notFound(sql.ErrNoRows, "policy", p.ID)
		}
		return enqueue(ctx, tx, eventCatalogChanged, "")
	})
	if err != nil {
		return p, err
	}
	return s.GetPolicy(ctx, p.ID)
}

func policyErr(err error) error {
	if err != nil && strings.Contains(err.Error(), "FOREIGN KEY") {
		return apperr.Validation{"roleId": "unknown role"}
	}
	return conflict(err, "policy with this name")
}

func (s *Store) GetPolicy(ctx context.Context, id string) (policy.Policy, error) {
	p, err := scanPolicy(s.db.QueryRowContext(ctx, `SELECT `+policyColumns+` FROM policies WHERE id = ?`, id))
	return p, notFound(err, "policy", id)
}

func (s *Store) ListPolicies(ctx context.Context) ([]policy.Policy, error) {
	return queryAll(ctx, s.db, scanPolicy, `SELECT `+policyColumns+` FROM policies ORDER BY name`)
}

// --- separation of duties ---

func (s *Store) CreateSoDRule(ctx context.Context, r access.SoDRule) (access.SoDRule, error) {
	if r.ID == "" {
		r.ID = NewID("sod")
	}
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO sod_rules (id, name, application_id, entitlement_a, entitlement_b, description, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			r.ID, r.Name, r.ApplicationID, r.EntitlementA, r.EntitlementB, r.Description, FormatTime(time.Now())); err != nil {
			return err
		}
		return enqueue(ctx, tx, eventCatalogChanged, "")
	})
	if err != nil && strings.Contains(err.Error(), "FOREIGN KEY") {
		return r, apperr.Validation{"applicationId": "unknown application"}
	}
	return r, conflict(err, "rule with this name")
}

func (s *Store) ListSoDRules(ctx context.Context) ([]access.SoDRule, error) {
	return queryAll(ctx, s.db, func(r scanner) (access.SoDRule, error) {
		var x access.SoDRule
		return x, r.Scan(&x.ID, &x.Name, &x.ApplicationID, &x.EntitlementA, &x.EntitlementB, &x.Description)
	}, `SELECT id, name, application_id, entitlement_a, entitlement_b, description FROM sod_rules ORDER BY name`)
}

// --- provisioned accounts ---

const accountColumns = `id, identity_id, application_id, target_account_id, target_user_name, active, entitlements, last_synced_at`

func scanAccount(r scanner) (provisioning.Account, error) {
	var a provisioning.Account
	var ents, synced string
	if err := r.Scan(&a.ID, &a.IdentityID, &a.ApplicationID, &a.TargetAccountID, &a.TargetUserName, &a.Active, &ents, &synced); err != nil {
		return a, err
	}
	a.LastSyncedAt = ParseTime(synced)
	return a, json.Unmarshal([]byte(ents), &a.Entitlements)
}

func (s *Store) ListAccounts(ctx context.Context, identityID string) ([]provisioning.Account, error) {
	q, args := `SELECT `+accountColumns+` FROM provisioned_accounts`, []any{}
	if identityID != "" {
		q += ` WHERE identity_id = ?`
		args = append(args, identityID)
	}
	return queryAll(ctx, s.db, scanAccount, q+` ORDER BY identity_id, application_id`, args...)
}

func (s *Store) UpsertAccount(ctx context.Context, a provisioning.Account) error {
	if a.Entitlements == nil {
		a.Entitlements = []string{}
	}
	ents, _ := json.Marshal(a.Entitlements)
	_, err := s.db.ExecContext(ctx, `INSERT INTO provisioned_accounts (id, identity_id, application_id, target_account_id, target_user_name, active, entitlements, last_synced_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (identity_id, application_id) DO UPDATE SET
			target_account_id = excluded.target_account_id, target_user_name = excluded.target_user_name,
			active = excluded.active, entitlements = excluded.entitlements, last_synced_at = excluded.last_synced_at`,
		NewID("acct"), a.IdentityID, a.ApplicationID, a.TargetAccountID, a.TargetUserName, a.Active, string(ents), FormatTime(a.LastSyncedAt))
	return err
}

// --- provisioning operations ---

const operationColumns = `id, identity_id, application_id, operation, status, attempt_count, COALESCE(retry_of, ''), request_summary, error_message, created_at, completed_at`

func scanOperation(r scanner) (provisioning.Operation, error) {
	var op provisioning.Operation
	var summary, created string
	var completed sql.NullString
	err := r.Scan(&op.ID, &op.IdentityID, &op.ApplicationID, &op.Operation, &op.Status, &op.AttemptCount, &op.RetryOf, &summary, &op.ErrorMessage, &created, &completed)
	op.RequestSummary, op.CreatedAt = json.RawMessage(summary), ParseTime(created)
	if completed.Valid {
		t := ParseTime(completed.String)
		op.CompletedAt = &t
	}
	return op, err
}

func (s *Store) CreateOperation(ctx context.Context, op provisioning.Operation) (provisioning.Operation, error) {
	op.ID, op.CreatedAt = NewID("op"), time.Now().UTC()
	_, err := s.db.ExecContext(ctx, `INSERT INTO provisioning_operations (id, identity_id, application_id, operation, status, attempt_count, retry_of, request_summary, error_message, created_at)
		VALUES (?, ?, ?, ?, ?, ?, NULLIF(?, ''), ?, ?, ?)`,
		op.ID, op.IdentityID, op.ApplicationID, op.Operation, op.Status, op.AttemptCount, op.RetryOf, string(rawOrEmpty(op.RequestSummary)), op.ErrorMessage, FormatTime(op.CreatedAt))
	return op, err
}

func (s *Store) FinishOperation(ctx context.Context, op provisioning.Operation) error {
	var completed any
	if op.CompletedAt != nil {
		completed = FormatTime(*op.CompletedAt)
	}
	_, err := s.db.ExecContext(ctx, `UPDATE provisioning_operations SET operation = ?, status = ?, request_summary = ?, error_message = ?, completed_at = ? WHERE id = ?`,
		op.Operation, op.Status, string(rawOrEmpty(op.RequestSummary)), op.ErrorMessage, completed, op.ID)
	return err
}

func (s *Store) GetOperation(ctx context.Context, id string) (provisioning.Operation, error) {
	op, err := scanOperation(s.db.QueryRowContext(ctx, `SELECT `+operationColumns+` FROM provisioning_operations WHERE id = ?`, id))
	return op, notFound(err, "operation", id)
}

func (s *Store) ListOperations(ctx context.Context, q provisioning.OperationQuery) ([]provisioning.Operation, error) {
	sqlq, args := `SELECT `+operationColumns+` FROM provisioning_operations WHERE 1 = 1`, []any{}
	if q.IdentityID != "" {
		sqlq += ` AND identity_id = ?`
		args = append(args, q.IdentityID)
	}
	if q.Status != "" {
		sqlq += ` AND status = ?`
		args = append(args, q.Status)
	}
	return queryAll(ctx, s.db, scanOperation, sqlq+` ORDER BY created_at DESC, rowid DESC LIMIT ?`, append(args, limit(q.Limit))...)
}

func (s *Store) SupersedeFailed(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE provisioning_operations SET status = 'superseded' WHERE id = ? AND status = 'failed'`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("%w: operation %s is not failed", apperr.ErrConflict, id)
	}
	return nil
}

func (s *Store) SupersedeEarlierFailures(ctx context.Context, op provisioning.Operation) error {
	_, err := s.db.ExecContext(ctx, `UPDATE provisioning_operations SET status = 'superseded'
		WHERE identity_id = ? AND application_id = ? AND status = 'failed' AND id <> ? AND created_at <= ?`,
		op.IdentityID, op.ApplicationID, op.ID, FormatTime(op.CreatedAt))
	return err
}

// --- audit ---

func (s *Store) RecordAudit(ctx context.Context, e audit.Event) error {
	if e.ID == "" {
		e.ID = NewID("evt")
	}
	if e.CreatedAt.IsZero() {
		e.CreatedAt = time.Now()
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO audit_events (id, actor, action, entity_type, entity_id, details, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		e.ID, e.Actor, e.Action, e.EntityType, e.EntityID, string(rawOrEmpty(e.Details)), FormatTime(e.CreatedAt))
	return err
}

func (s *Store) ListAudit(ctx context.Context, q audit.Query) ([]audit.Event, error) {
	sqlq, args := `SELECT id, actor, action, entity_type, entity_id, details, created_at FROM audit_events WHERE 1 = 1`, []any{}
	if q.EntityType != "" {
		sqlq += ` AND entity_type = ?`
		args = append(args, q.EntityType)
	}
	if q.EntityID != "" {
		sqlq += ` AND entity_id = ?`
		args = append(args, q.EntityID)
	}
	return queryAll(ctx, s.db, func(r scanner) (audit.Event, error) {
		var e audit.Event
		var details, created string
		err := r.Scan(&e.ID, &e.Actor, &e.Action, &e.EntityType, &e.EntityID, &details, &created)
		e.Details, e.CreatedAt = json.RawMessage(details), ParseTime(created)
		return e, err
	}, sqlq+` ORDER BY seq DESC LIMIT ?`, append(args, limit(q.Limit))...)
}

// --- overview ---

type Overview struct {
	Identities       int `json:"identities"`
	ActiveIdentities int `json:"activeIdentities"`
	ActiveAccounts   int `json:"activeAccounts"`
	FailedOperations int `json:"failedOperations"`
}

func (s *Store) Overview(ctx context.Context) (Overview, error) {
	var o Overview
	err := s.db.QueryRowContext(ctx, `SELECT
		(SELECT COUNT(*) FROM identities),
		(SELECT COUNT(*) FROM identities WHERE employment_status = 'active'),
		(SELECT COUNT(*) FROM provisioned_accounts WHERE active = 1),
		(SELECT COUNT(*) FROM provisioning_operations WHERE status = 'failed')`).
		Scan(&o.Identities, &o.ActiveIdentities, &o.ActiveAccounts, &o.FailedOperations)
	return o, err
}

func (s *Store) Ping(ctx context.Context) error { return s.db.PingContext(ctx) }

func rawOrEmpty(r json.RawMessage) json.RawMessage {
	if len(r) == 0 {
		return json.RawMessage(`{}`)
	}
	return r
}

func limit(n int) int {
	if n <= 0 || n > 500 {
		return 200
	}
	return n
}
