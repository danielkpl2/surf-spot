-- Transactional outbox: changes that require provisioning are recorded in the
-- same transaction as the change itself, then consumed by a background worker.
CREATE TABLE outbox_events (
    seq             INTEGER PRIMARY KEY AUTOINCREMENT,
    type            TEXT NOT NULL CHECK (type IN ('identity.changed', 'catalog.changed')),
    identity_id     TEXT NOT NULL DEFAULT '', -- '' for catalog-wide events
    status          TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'processing', 'done', 'dead')),
    attempts        INTEGER NOT NULL DEFAULT 0,
    next_attempt_at TEXT NOT NULL,
    last_error      TEXT NOT NULL DEFAULT '',
    created_at      TEXT NOT NULL,
    processed_at    TEXT
);

CREATE INDEX outbox_events_due ON outbox_events (status, next_attempt_at);
