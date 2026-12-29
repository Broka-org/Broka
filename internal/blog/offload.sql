CREATE TABLE blog_retired_objects(object_key text PRIMARY KEY);
ALTER TABLE blog_covers ADD COLUMN object_key text;
ALTER TABLE blog_covers ALTER COLUMN body DROP NOT NULL;
CREATE UNIQUE INDEX ON blog_covers(object_key) WHERE object_key IS NOT NULL AND body IS NOT NULL;
CREATE FUNCTION blog_covers_offload() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF TG_OP='DELETE' THEN
  IF OLD.object_key IS NOT NULL THEN INSERT INTO blog_retired_objects VALUES(OLD.object_key) ON CONFLICT DO NOTHING; END IF;
  RETURN OLD;
 END IF;
 IF TG_OP='UPDATE' AND OLD.object_key IS NOT NULL THEN
  IF NEW.body IS NULL AND OLD.body IS NOT NULL AND NEW.object_key=OLD.object_key THEN RETURN NEW; END IF;
  INSERT INTO blog_retired_objects VALUES(OLD.object_key) ON CONFLICT DO NOTHING;
 END IF;
 NEW.object_key=NULL;
 IF NEW.body IS NOT NULL AND EXISTS(SELECT FROM blog_settings WHERE storage='s3') THEN NEW.object_key=gen_random_uuid()::text; END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER blog_covers_offload BEFORE INSERT OR UPDATE OF body OR DELETE ON blog_covers FOR EACH ROW EXECUTE FUNCTION blog_covers_offload();
ALTER TABLE blog_recordings ALTER COLUMN content SET STORAGE EXTERNAL;
