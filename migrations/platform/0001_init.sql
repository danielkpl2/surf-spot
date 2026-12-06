CREATE TABLE identities (
    id                TEXT PRIMARY KEY,
    external_id       TEXT UNIQUE,
    user_name         TEXT NOT NULL UNIQUE,
    given_name        TEXT NOT NULL,
    family_name       TEXT NOT NULL,
    email             TEXT NOT NULL,
    department        TEXT NOT NULL DEFAULT '',
    job_title         TEXT NOT NULL DEFAULT '',
    employment_status TEXT NOT NULL CHECK (employment_status IN ('active', 'inactive', 'terminated')),
    created_at        TEXT NOT NULL,
    updated_at        TEXT NOT NULL
);

CREATE TABLE applications (
    id         TEXT PRIMARY KEY,
    name       TEXT NOT NULL UNIQUE,
    type       TEXT NOT NULL CHECK (type IN ('scim')),
    base_url   TEXT NOT NULL,
    enabled    INTEGER NOT NULL DEFAULT 1,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE TABLE roles (
    id          TEXT PRIMARY KEY,
    name        TEXT NOT NULL UNIQUE,
    description TEXT NOT NULL DEFAULT ''
);

CREATE TABLE role_entitlements (
    role_id        TEXT NOT NULL REFERENCES roles (id) ON DELETE CASCADE,
    application_id TEXT NOT NULL REFERENCES applications (id) ON DELETE CASCADE,
    entitlement    TEXT NOT NULL,
    PRIMARY KEY (role_id, application_id, entitlement)
);

CREATE TABLE policies (
    id                TEXT PRIMARY KEY,
    name              TEXT NOT NULL UNIQUE,
    enabled           INTEGER NOT NULL DEFAULT 1,
    department        TEXT NOT NULL DEFAULT '',
    employment_status TEXT NOT NULL DEFAULT '',
    role_id           TEXT NOT NULL REFERENCES roles (id),
    created_at        TEXT NOT NULL,
    updated_at        TEXT NOT NULL
);

CREATE TABLE provisioned_accounts (
    id                TEXT PRIMARY KEY,
    identity_id       TEXT NOT NULL REFERENCES identities (id),
    application_id    TEXT NOT NULL REFERENCES applications (id),
    target_account_id TEXT NOT NULL,
    target_user_name  TEXT NOT NULL,
    active            INTEGER NOT NULL,
    entitlements      TEXT NOT NULL DEFAULT '[]',
    last_synced_at    TEXT NOT NULL,
    UNIQUE (identity_id, application_id)
);

CREATE TABLE provisioning_operations (
    id              TEXT PRIMARY KEY,
    identity_id     TEXT NOT NULL REFERENCES identities (id),
    application_id  TEXT NOT NULL REFERENCES applications (id),
    operation       TEXT NOT NULL CHECK (operation IN ('reconcile', 'create', 'update', 'deactivate', 'noop')),
    status          TEXT NOT NULL CHECK (status IN ('pending', 'succeeded', 'failed', 'superseded')),
    attempt_count   INTEGER NOT NULL DEFAULT 1,
    retry_of        TEXT REFERENCES provisioning_operations (id),
    request_summary TEXT NOT NULL DEFAULT '{}',
    error_message   TEXT NOT NULL DEFAULT '',
    created_at      TEXT NOT NULL,
    completed_at    TEXT
);

CREATE INDEX provisioning_operations_identity ON provisioning_operations (identity_id, created_at);
CREATE INDEX provisioning_operations_status ON provisioning_operations (status);

CREATE TABLE audit_events (
    seq         INTEGER PRIMARY KEY AUTOINCREMENT,
    id          TEXT NOT NULL UNIQUE,
    actor       TEXT NOT NULL,
    action      TEXT NOT NULL,
    entity_type TEXT NOT NULL,
    entity_id   TEXT NOT NULL,
    details     TEXT NOT NULL DEFAULT '{}',
    created_at  TEXT NOT NULL
);

CREATE INDEX audit_events_entity ON audit_events (entity_type, entity_id);
