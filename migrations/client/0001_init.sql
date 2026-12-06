CREATE TABLE users (
    id           TEXT PRIMARY KEY,
    external_id  TEXT UNIQUE,
    user_name    TEXT NOT NULL UNIQUE,
    given_name   TEXT NOT NULL DEFAULT '',
    family_name  TEXT NOT NULL DEFAULT '',
    email        TEXT NOT NULL DEFAULT '',
    title        TEXT NOT NULL DEFAULT '',
    active       INTEGER NOT NULL,
    entitlements TEXT NOT NULL DEFAULT '[]',
    version      INTEGER NOT NULL DEFAULT 1,
    created_at   TEXT NOT NULL,
    updated_at   TEXT NOT NULL
);
