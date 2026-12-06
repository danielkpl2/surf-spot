// Package simclient is the simulated target application: a SCIM 2.0 service
// with its own account store, demo-only admin endpoints and an HTML page that
// shows accounts as this system sees them. It shares nothing with the
// platform except the SCIM wire format.
package simclient

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/danielkpl2/surf-spot/internal/scim"
	"github.com/danielkpl2/surf-spot/internal/storage/sqlite"
)

var (
	errNotFound = errors.New("user not found")
	errConflict = errors.New("user already exists")
)

type user struct {
	ID           string
	ExternalID   string
	UserName     string
	GivenName    string
	FamilyName   string
	Email        string
	Title        string
	Active       bool
	Entitlements []string
	Version      int
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

func (u user) toSCIM(baseURL string) scim.User {
	active := u.Active
	return scim.User{
		Schemas:    []string{scim.SchemaUser},
		ID:         u.ID,
		ExternalID: u.ExternalID,
		UserName:   u.UserName,
		Name: &scim.Name{
			GivenName: u.GivenName, FamilyName: u.FamilyName,
			Formatted: strings.TrimSpace(u.GivenName + " " + u.FamilyName),
		},
		Emails:       scim.WorkEmail(u.Email),
		Title:        u.Title,
		Active:       &active,
		Entitlements: scim.MultiValues(u.Entitlements),
		Meta: &scim.Meta{
			ResourceType: "User",
			Created:      u.CreatedAt.UTC().Format(time.RFC3339),
			LastModified: u.UpdatedAt.UTC().Format(time.RFC3339),
			Location:     baseURL + "/Users/" + u.ID,
			Version:      `W/"` + itoa(u.Version) + `"`,
		},
	}
}

type store struct {
	db *sql.DB
}

const userColumns = `id, COALESCE(external_id, ''), user_name, given_name, family_name, email, title, active, entitlements, version, created_at, updated_at`

func scanUser(row interface{ Scan(...any) error }) (user, error) {
	var u user
	var ents, created, updated string
	err := row.Scan(&u.ID, &u.ExternalID, &u.UserName, &u.GivenName, &u.FamilyName, &u.Email, &u.Title, &u.Active, &ents, &u.Version, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return u, errNotFound
	}
	if err != nil {
		return u, err
	}
	u.CreatedAt, u.UpdatedAt = sqlite.ParseTime(created), sqlite.ParseTime(updated)
	err = json.Unmarshal([]byte(ents), &u.Entitlements)
	return u, err
}

func (s *store) create(ctx context.Context, u user) (user, error) {
	now := time.Now()
	u.ID, u.Version, u.CreatedAt, u.UpdatedAt = sqlite.NewID("usr"), 1, now, now
	ents, _ := json.Marshal(nonNil(u.Entitlements))
	_, err := s.db.ExecContext(ctx, `INSERT INTO users (id, external_id, user_name, given_name, family_name, email, title, active, entitlements, version, created_at, updated_at)
		VALUES (?, NULLIF(?, ''), ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		u.ID, u.ExternalID, u.UserName, u.GivenName, u.FamilyName, u.Email, u.Title, u.Active, string(ents), u.Version, sqlite.FormatTime(now), sqlite.FormatTime(now))
	if err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed") {
		return user{}, errConflict
	}
	return u, err
}

func (s *store) get(ctx context.Context, id string) (user, error) {
	return scanUser(s.db.QueryRowContext(ctx, `SELECT `+userColumns+` FROM users WHERE id = ?`, id))
}

// list returns all users, or those matching f.
func (s *store) list(ctx context.Context, f *scim.Filter) ([]user, error) {
	q, args := `SELECT `+userColumns+` FROM users`, []any{}
	if f != nil {
		col := "external_id"
		if f.Attribute == "userName" {
			col = "user_name"
		}
		q += ` WHERE ` + col + ` = ?`
		args = append(args, f.Value)
	}
	rows, err := s.db.QueryContext(ctx, q+` ORDER BY created_at, id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []user
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

func (s *store) update(ctx context.Context, u user) (user, error) {
	u.Version++
	u.UpdatedAt = time.Now()
	ents, _ := json.Marshal(nonNil(u.Entitlements))
	res, err := s.db.ExecContext(ctx, `UPDATE users SET user_name = ?, given_name = ?, family_name = ?, email = ?, title = ?, active = ?, entitlements = ?, version = ?, updated_at = ? WHERE id = ?`,
		u.UserName, u.GivenName, u.FamilyName, u.Email, u.Title, u.Active, string(ents), u.Version, sqlite.FormatTime(u.UpdatedAt), u.ID)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE constraint failed") {
			return user{}, errConflict
		}
		return user{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return user{}, errNotFound
	}
	return u, nil
}

func (s *store) reset(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM users`)
	return err
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
