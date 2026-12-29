-- Bind every short-lived code to the grant active at approval.
ALTER TABLE blog_sso_codes ADD COLUMN grant_token text NOT NULL DEFAULT '';
CREATE TABLE blog_sso_revocations(
 grant_token text PRIMARY KEY, subject text NOT NULL, peer text NOT NULL,
 due timestamptz NOT NULL DEFAULT now()+interval '15 seconds',
 attempt int NOT NULL DEFAULT 0
);
CREATE INDEX blog_sso_retry ON blog_sso_revocations(peer,due);
CREATE INDEX blog_sso_accounts ON blog_people(id DESC) WHERE sso_grant<>'';
