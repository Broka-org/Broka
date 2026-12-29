ALTER TABLE blog_settings ADD COLUMN bundle_epoch bigint NOT NULL DEFAULT 0,
 ADD COLUMN package_history jsonb NOT NULL DEFAULT '{}';
