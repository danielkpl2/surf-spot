CREATE TABLE sod_rules (
    id             TEXT PRIMARY KEY,
    name           TEXT NOT NULL UNIQUE,
    application_id TEXT NOT NULL REFERENCES applications (id) ON DELETE CASCADE,
    entitlement_a  TEXT NOT NULL,
    entitlement_b  TEXT NOT NULL,
    description    TEXT NOT NULL DEFAULT '',
    created_at     TEXT NOT NULL,
    CHECK (entitlement_a <> entitlement_b)
);

-- Add the 'blocked' status (SQLite cannot alter a CHECK constraint, so rebuild the table).
CREATE TABLE provisioning_operations_new (
    id              TEXT PRIMARY KEY,
    identity_id     TEXT NOT NULL REFERENCES identities (id),
    application_id  TEXT NOT NULL REFERENCES applications (id),
    operation       TEXT NOT NULL CHECK (operation IN ('reconcile', 'create', 'update', 'deactivate', 'noop')),
    status          TEXT NOT NULL CHECK (status IN ('pending', 'succeeded', 'failed', 'superseded', 'blocked')),
    attempt_count   INTEGER NOT NULL DEFAULT 1,
    retry_of        TEXT REFERENCES provisioning_operations_new (id),
    request_summary TEXT NOT NULL DEFAULT '{}',
    error_message   TEXT NOT NULL DEFAULT '',
    created_at      TEXT NOT NULL,
    completed_at    TEXT
);
INSERT INTO provisioning_operations_new SELECT * FROM provisioning_operations;
DROP TABLE provisioning_operations;
ALTER TABLE provisioning_operations_new RENAME TO provisioning_operations;
CREATE INDEX provisioning_operations_identity ON provisioning_operations (identity_id, created_at);
CREATE INDEX provisioning_operations_status ON provisioning_operations (status);
