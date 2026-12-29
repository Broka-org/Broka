CREATE TABLE blog_settings(
 singleton boolean PRIMARY KEY DEFAULT true CHECK(singleton),
 fa text NOT NULL DEFAULT 'بروکا بلاگ', en text NOT NULL DEFAULT 'Broka Blog',
 intro_fa text NOT NULL DEFAULT 'نوشته‌ها و دیدگاه‌ها',
 intro_en text NOT NULL DEFAULT 'Stories and perspectives',
 display text NOT NULL DEFAULT '{}', comments boolean NOT NULL DEFAULT true, sync boolean NOT NULL DEFAULT false
);
INSERT INTO blog_settings DEFAULT VALUES;
CREATE TABLE blog_people(
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 email text UNIQUE NOT NULL, name text UNIQUE NOT NULL, pass text NOT NULL,
 admin boolean NOT NULL DEFAULT false, disabled boolean NOT NULL DEFAULT false,
 display text NOT NULL DEFAULT '{}'
);
CREATE TABLE blog_sessions(token bytea PRIMARY KEY,uid bigint NOT NULL REFERENCES blog_people ON DELETE CASCADE,expires timestamptz NOT NULL);
CREATE INDEX blog_session_ttl ON blog_sessions(expires);
CREATE TABLE blog_limits(id text PRIMARY KEY,n int NOT NULL,until_at timestamptz NOT NULL);
CREATE TABLE blog_articles(
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,uid bigint NOT NULL REFERENCES blog_people,
 bridge_key text UNIQUE NOT NULL DEFAULT replace(gen_random_uuid()::text,'-',''),
 slug text UNIQUE NOT NULL, title text NOT NULL, summary text NOT NULL,
 body text NOT NULL, section text NOT NULL, cover int NOT NULL CHECK(cover BETWEEN 1 AND 4),
 published timestamptz, updated timestamptz NOT NULL DEFAULT now(), featured boolean NOT NULL DEFAULT false,
 language text NOT NULL,revision bigint NOT NULL DEFAULT 1, synced bigint NOT NULL DEFAULT 0,
 next_sync timestamptz, tries int NOT NULL DEFAULT 0,topic bigint, replies int NOT NULL DEFAULT 0,
 discussion boolean NOT NULL DEFAULT false, last_error text NOT NULL DEFAULT ''
);
CREATE INDEX blog_feed ON blog_articles(featured DESC,published DESC,id DESC) WHERE published IS NOT NULL;
CREATE INDEX blog_sync ON blog_articles(next_sync) WHERE next_sync IS NOT NULL;
CREATE TABLE blog_revisions(article bigint REFERENCES blog_articles,version bigint, snapshot jsonb NOT NULL, saved timestamptz NOT NULL DEFAULT now(), PRIMARY KEY(article,version));
CREATE TABLE blog_comments(id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,article bigint REFERENCES blog_articles,name text NOT NULL,body text NOT NULL,approved boolean NOT NULL DEFAULT false,created timestamptz NOT NULL DEFAULT now());
CREATE INDEX blog_responses ON blog_comments(article,id DESC);
CREATE TABLE blog_audit(id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,uid bigint REFERENCES blog_people,action text NOT NULL,target bigint NOT NULL,created timestamptz DEFAULT now());
