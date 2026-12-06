-- Non-human identities (service accounts, AI agents) owned by a human identity.
ALTER TABLE identities ADD COLUMN kind TEXT NOT NULL DEFAULT 'human' CHECK (kind IN ('human', 'service', 'agent'));
ALTER TABLE identities ADD COLUMN owner_id TEXT REFERENCES identities (id);
CREATE INDEX identities_owner ON identities (owner_id);

-- Policies can be restricted to a kind of identity ('' = any).
ALTER TABLE policies ADD COLUMN kind TEXT NOT NULL DEFAULT '' CHECK (kind IN ('', 'human', 'service', 'agent'));

-- The seeded department policies are meant for people.
UPDATE policies SET kind = 'human' WHERE id IN ('pol_engineering', 'pol_finance');
