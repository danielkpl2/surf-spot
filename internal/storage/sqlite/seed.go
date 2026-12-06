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
	SeedSoDRuleID         = "sod_developer_finance"
	SeedRoleAgent         = "role_agent"
	SeedPolicyAgents      = "pol_agents"
	SeedAgentID           = "idn_alice_agent"
)

// Seed inserts the demo data if missing. Existing rows (including edits made
// during a demo) are left untouched, except that the Company Portal's SCIM and
// console URLs follow the current configuration (they differ between local,
// Docker and Kubernetes runs). consoleURL may be empty.
func (s *Store) Seed(ctx context.Context, clientBaseURL, consoleURL string) error {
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
		{`UPDATE applications SET base_url = ?, console_url = ? WHERE id = ?`, []any{clientBaseURL, consoleURL, SeedAppID}},
		{`INSERT OR IGNORE INTO roles (id, name, description) VALUES (?, 'engineering', 'Engineering staff')`, []any{SeedRoleEngineering}},
		{`INSERT OR IGNORE INTO roles (id, name, description) VALUES (?, 'finance', 'Finance staff')`, []any{SeedRoleFinance}},
		{`INSERT OR IGNORE INTO role_entitlements (role_id, application_id, entitlement) VALUES (?, ?, 'developer')`, []any{SeedRoleEngineering, SeedAppID}},
		{`INSERT OR IGNORE INTO role_entitlements (role_id, application_id, entitlement) VALUES (?, ?, 'finance')`, []any{SeedRoleFinance, SeedAppID}},
		{`INSERT OR IGNORE INTO policies (id, name, enabled, department, employment_status, kind, role_id, created_at, updated_at) VALUES (?, 'Active Engineering employees', 1, 'Engineering', 'active', 'human', ?, ?, ?)`,
			[]any{SeedPolicyEngineering, SeedRoleEngineering, now, now}},
		{`INSERT OR IGNORE INTO policies (id, name, enabled, department, employment_status, kind, role_id, created_at, updated_at) VALUES (?, 'Active Finance employees', 1, 'Finance', 'active', 'human', ?, ?, ?)`,
			[]any{SeedPolicyFinance, SeedRoleFinance, now, now}},
		{`INSERT OR IGNORE INTO sod_rules (id, name, application_id, entitlement_a, entitlement_b, description, created_at)
			VALUES (?, 'Developers cannot hold finance access', ?, 'developer', 'finance', 'People who change code must not also approve payments.', ?)`,
			[]any{SeedSoDRuleID, SeedAppID, now}},
		{`INSERT OR IGNORE INTO identities (id, user_name, given_name, family_name, email, department, job_title, employment_status, created_at, updated_at)
			VALUES (?, 'alice@example.test', 'Alice', 'Smith', 'alice@example.test', 'Engineering', 'Software Engineer', 'active', ?, ?)`,
			[]any{SeedAliceID, now, now}},
		{`INSERT OR IGNORE INTO roles (id, name, description) VALUES (?, 'ai-agent', 'Read-only access for AI agents')`, []any{SeedRoleAgent}},
		{`INSERT OR IGNORE INTO role_entitlements (role_id, application_id, entitlement) VALUES (?, ?, 'read-only')`, []any{SeedRoleAgent, SeedAppID}},
		{`INSERT OR IGNORE INTO policies (id, name, enabled, department, employment_status, kind, role_id, created_at, updated_at) VALUES (?, 'AI agents get read-only access', 1, '', 'active', 'agent', ?, ?, ?)`,
			[]any{SeedPolicyAgents, SeedRoleAgent, now, now}},
		{`INSERT OR IGNORE INTO identities (id, user_name, given_name, family_name, email, department, job_title, employment_status, kind, owner_id, created_at, updated_at)
			VALUES (?, 'alice-agent@agents.example.test', 'Alice''s', 'Coding Agent', 'alice-agent@agents.example.test', 'Engineering', 'AI coding agent', 'active', 'agent', ?, ?, ?)`,
			[]any{SeedAgentID, SeedAliceID, now, now}},
	}
	for _, st := range stmts {
		if _, err := tx.ExecContext(ctx, st.q, st.args...); err != nil {
			return err
		}
	}
	return tx.Commit()
}
