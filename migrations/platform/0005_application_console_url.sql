-- Browser-facing URL of the application's own UI, when it differs from the
-- SCIM base URL's origin (e.g. inside Docker or Kubernetes).
ALTER TABLE applications ADD COLUMN console_url TEXT NOT NULL DEFAULT '';
