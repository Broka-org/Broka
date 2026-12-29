CREATE TABLE blog_logo(singleton boolean PRIMARY KEY DEFAULT true CHECK(singleton),body bytea NOT NULL);
CREATE TABLE blog_covers(article bigint REFERENCES blog_articles ON DELETE CASCADE,version bigint NOT NULL,body bytea NOT NULL,PRIMARY KEY(article,version));
ALTER TABLE blog_articles ADD COLUMN asset bigint;
ALTER TABLE blog_articles ADD FOREIGN KEY(id,asset) REFERENCES blog_covers(article,version);
CREATE INDEX blog_sessions_users ON blog_sessions(uid);
CREATE INDEX blog_review ON blog_comments(approved,id DESC);
