ALTER TABLE blog_settings
 ADD COLUMN sso_enabled boolean NOT NULL DEFAULT false,
 ADD COLUMN sso_peer text NOT NULL DEFAULT '',
 ADD COLUMN sso_reverse boolean NOT NULL DEFAULT false,
 ADD COLUMN sso_profiles boolean NOT NULL DEFAULT true;
ALTER TABLE blog_people
 ADD COLUMN sso_sub text,
 ADD COLUMN sso_grant text NOT NULL DEFAULT '',
 ADD COLUMN sso_peer text NOT NULL DEFAULT '',
 ADD COLUMN sso_sync boolean NOT NULL DEFAULT true;
CREATE UNIQUE INDEX blog_sso_subject ON blog_people(sso_sub) WHERE sso_sub IS NOT NULL;
ALTER TABLE blog_sessions
 ADD COLUMN sso_sid uuid NOT NULL DEFAULT gen_random_uuid() UNIQUE,
 ADD COLUMN sso_from uuid,
 ADD COLUMN sso_checked timestamptz NOT NULL DEFAULT now();
CREATE INDEX blog_sso_source ON blog_sessions(sso_from) WHERE sso_from IS NOT NULL;
CREATE TABLE blog_sso_flows(
 state bytea PRIMARY KEY, challenge text NOT NULL, uid bigint REFERENCES blog_people ON DELETE CASCADE,
 local_token bytea REFERENCES blog_sessions(token) ON DELETE CASCADE,
 expires timestamptz NOT NULL DEFAULT now()+interval '5 minutes'
);
CREATE INDEX blog_sso_flow_ttl ON blog_sso_flows(expires);
CREATE TABLE blog_sso_codes(
 code bytea PRIMARY KEY, state bytea NOT NULL UNIQUE, challenge text NOT NULL,
 sid uuid NOT NULL REFERENCES blog_sessions(sso_sid) ON DELETE CASCADE,
 expires timestamptz NOT NULL DEFAULT now()+interval '60 seconds'
);
CREATE INDEX blog_sso_code_ttl ON blog_sso_codes(expires);

ALTER TABLE blog_settings ADD COLUMN sso_provision boolean NOT NULL DEFAULT false;
ALTER TABLE blog_people ALTER COLUMN email DROP NOT NULL,
 ADD COLUMN reader boolean NOT NULL DEFAULT false,
 ADD COLUMN sso_name text NOT NULL DEFAULT '',
 ADD COLUMN sso_contact text NOT NULL DEFAULT '',
 ADD COLUMN sso_synced timestamptz,
 ADD COLUMN sso_due timestamptz,
 ADD COLUMN sso_status text NOT NULL DEFAULT '',
 ADD COLUMN sso_attempt int NOT NULL DEFAULT 0,
 ADD COLUMN sso_managed boolean NOT NULL DEFAULT false;
CREATE INDEX blog_sso_due ON blog_people(sso_due) WHERE sso_due IS NOT NULL;
CREATE INDEX blog_sso_linked ON blog_people(id DESC) WHERE sso_sub IS NOT NULL;
