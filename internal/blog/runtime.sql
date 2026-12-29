CREATE TABLE blog_package_state(
 package text NOT NULL,
 uid bigint NOT NULL REFERENCES blog_people(id) ON DELETE CASCADE,
 data jsonb NOT NULL DEFAULT '{}' CHECK(jsonb_typeof(data)='object'),
 updated timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(package,uid)
);
CREATE INDEX ON blog_package_state(uid);
CREATE TABLE blog_package_site(
 package text PRIMARY KEY,
 data jsonb NOT NULL DEFAULT '{}' CHECK(jsonb_typeof(data)='object'),
 updated timestamptz NOT NULL DEFAULT now()
);
