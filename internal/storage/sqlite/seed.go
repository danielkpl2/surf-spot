package sqlite

import (
	"context"
	"time"
)

// Stable IDs for seeded records, so seeding is idempotent and the demo and
// tests can refer to them.
const (
	SeedAppID             = "app_company_portal"
	SeedRoleEngineering   = "role_engineering"
	SeedRoleFinance       = "role_finance"
	SeedPolicyEngineering = "pol_engineering"
	SeedPolicyFinance     = "pol_finance"
	SeedAliceID           = "idn_alice"
)

// Seed inserts the demo data if missing. Existing rows (including edits made
// during a demo) are left untouched.
func (s *Store) Seed(ctx context.Context, clientBaseURL string) error {
	now := FormatTime(time.Now())
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	stmts := []struct {
		q    string
		args []any
	}{
		{`INSERT OR IGNORE INTO applications (id, name, type, base_url, enabled, created_at, updated_at) VALUES (?, 'Company Portal', 'scim', ?, 1, ?, ?)`,
			[]any{SeedAppID, clientBaseURL, now, now}},
		{`INSERT OR IGNORE INTO roles (id, name, description) VALUES (?, 'engineering', 'Engineering staff')`, []any{SeedRoleEngineering}},
		{`INSERT OR IGNORE INTO roles (id, name, description) VALUES (?, 'finance', 'Finance staff')`, []any{SeedRoleFinance}},
		{`INSERT OR IGNORE INTO role_entitlements (role_id, application_id, entitlement) VALUES (?, ?, 'developer')`, []any{SeedRoleEngineering, SeedAppID}},
		{`INSERT OR IGNORE INTO role_entitlements (role_id, application_id, entitlement) VALUES (?, ?, 'finance')`, []any{SeedRoleFinance, SeedAppID}},
		{`INSERT OR IGNORE INTO policies (id, name, enabled, department, employment_status, role_id, created_at, updated_at) VALUES (?, 'Active Engineering employees', 1, 'Engineering', 'active', ?, ?, ?)`,
			[]any{SeedPolicyEngineering, SeedRoleEngineering, now, now}},
		{`INSERT OR IGNORE INTO policies (id, name, enabled, department, employment_status, role_id, created_at, updated_at) VALUES (?, 'Active Finance employees', 1, 'Finance', 'active', ?, ?, ?)`,
			[]any{SeedPolicyFinance, SeedRoleFinance, now, now}},
		{`INSERT OR IGNORE INTO identities (id, user_name, given_name, family_name, email, department, job_title, employment_status, created_at, updated_at)
			VALUES (?, 'alice@example.test', 'Alice', 'Smith', 'alice@example.test', 'Engineering', 'Software Engineer', 'active', ?, ?)`,
			[]any{SeedAliceID, now, now}},
	}
	for _, st := range stmts {
		if _, err := tx.ExecContext(ctx, st.q, st.args...); err != nil {
			return err
		}
	}
	return tx.Commit()
}
