package sqlite

import (
	"context"
	"database/sql"
	"time"

	"github.com/danielkpl2/surf-spot/internal/provisioning"
)

const (
	eventIdentityChanged = provisioning.EventIdentityChanged
	eventCatalogChanged  = provisioning.EventCatalogChanged
)

var _ provisioning.EventStore = (*Store)(nil)

func (s *Store) inTx(ctx context.Context, fn func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// enqueue records an outbox event in the caller's transaction, so the event
// exists if and only if the change that caused it was committed.
func enqueue(ctx context.Context, tx *sql.Tx, typ provisioning.EventType, identityID string) error {
	now := FormatTime(time.Now())
	_, err := tx.ExecContext(ctx, `INSERT INTO outbox_events (type, identity_id, next_attempt_at, created_at) VALUES (?, ?, ?, ?)`,
		typ, identityID, now, now)
	return err
}

const eventColumns = `seq, type, identity_id, status, attempts, next_attempt_at, last_error, created_at, processed_at`

func scanEvent(r scanner) (provisioning.Event, error) {
	var e provisioning.Event
	var next, created string
	var processed sql.NullString
	err := r.Scan(&e.Seq, &e.Type, &e.IdentityID, &e.Status, &e.Attempts, &next, &e.LastError, &created, &processed)
	e.NextAttemptAt, e.CreatedAt = ParseTime(next), ParseTime(created)
	if processed.Valid {
		t := ParseTime(processed.String)
		e.ProcessedAt = &t
	}
	return e, err
}

// ClaimDueEvents atomically marks up to limit due pending events as
// processing and returns them, oldest first.
func (s *Store) ClaimDueEvents(ctx context.Context, now time.Time, limit int) ([]provisioning.Event, error) {
	return queryAll(ctx, s.db, scanEvent, `UPDATE outbox_events SET status = 'processing'
		WHERE seq IN (SELECT seq FROM outbox_events WHERE status = 'pending' AND next_attempt_at <= ? ORDER BY seq LIMIT ?)
		RETURNING `+eventColumns, FormatTime(now), limit)
}

func (s *Store) CompleteEvent(ctx context.Context, seq int64) error {
	_, err := s.db.ExecContext(ctx, `UPDATE outbox_events SET status = 'done', attempts = attempts + 1, last_error = '', processed_at = ? WHERE seq = ?`,
		FormatTime(time.Now()), seq)
	return err
}

// FailEvent records a failed attempt: back to pending at next, or dead.
func (s *Store) FailEvent(ctx context.Context, seq int64, cause string, next time.Time, dead bool) error {
	status := "pending"
	if dead {
		status = "dead"
	}
	_, err := s.db.ExecContext(ctx, `UPDATE outbox_events SET status = ?, attempts = attempts + 1, last_error = ?, next_attempt_at = ?, processed_at = ? WHERE seq = ?`,
		status, cause, FormatTime(next), FormatTime(time.Now()), seq)
	return err
}

// ReleaseProcessing returns events left in processing (e.g. after a crash)
// to pending. Called once at worker start-up.
func (s *Store) ReleaseProcessing(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `UPDATE outbox_events SET status = 'pending' WHERE status = 'processing'`)
	return err
}

func (s *Store) ListEvents(ctx context.Context, status string, limit_ int) ([]provisioning.Event, error) {
	q, args := `SELECT `+eventColumns+` FROM outbox_events`, []any{}
	if status != "" {
		q += ` WHERE status = ?`
		args = append(args, status)
	}
	return queryAll(ctx, s.db, scanEvent, q+` ORDER BY seq DESC LIMIT ?`, append(args, limit(limit_))...)
}

// EventCounts returns the number of events per status.
func (s *Store) EventCounts(ctx context.Context) (map[string]int, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT status, COUNT(*) FROM outbox_events GROUP BY status`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{"pending": 0, "processing": 0, "done": 0, "dead": 0}
	for rows.Next() {
		var st string
		var n int
		if err := rows.Scan(&st, &n); err != nil {
			return nil, err
		}
		out[st] = n
	}
	return out, rows.Err()
}
