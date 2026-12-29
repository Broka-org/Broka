
ALTER TABLE blog_settings ADD COLUMN extensions text[] NOT NULL DEFAULT '{}',
 ADD COLUMN remote_media boolean NOT NULL DEFAULT false, ADD COLUMN storage text NOT NULL DEFAULT 'local',
 ADD COLUMN media_mb int NOT NULL DEFAULT 12 CHECK(media_mb BETWEEN 1 AND 32),
 ADD COLUMN library_members boolean NOT NULL DEFAULT false,
 ADD COLUMN catalog_version bigint NOT NULL DEFAULT 0,
 ADD COLUMN interface_labels jsonb NOT NULL DEFAULT '{}';
CREATE TABLE blog_addons(id text PRIMARY KEY, version bigint NOT NULL, digest text NOT NULL, payload bytea NOT NULL);
CREATE TABLE blog_recordings(
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(), owner bigint NOT NULL REFERENCES blog_people,
 title text NOT NULL, mime text NOT NULL, src text NOT NULL DEFAULT '', backend text NOT NULL,
 content bytea, bytes bigint NOT NULL, audience text NOT NULL CHECK(audience IN ('private','members','public')),
 profile boolean NOT NULL DEFAULT false, created timestamptz NOT NULL DEFAULT now());
CREATE INDEX ON blog_recordings(owner,created DESC);
CREATE UNIQUE INDEX ON blog_recordings(owner) WHERE profile;
