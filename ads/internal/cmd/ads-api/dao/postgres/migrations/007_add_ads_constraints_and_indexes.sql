-- Three things the table was missing.
--
-- 1. An index for "the ads of one user", the user_id filter of GET /ads. Without it that filter reads the
--    whole table. The columns follow the order of the list (newest first, ties broken by id), so the
--    index serves the filter, the sort and the pagination cursor at once.
--    On a large live table, create the indexes with CREATE INDEX CONCURRENTLY to avoid blocking writes.
CREATE INDEX IF NOT EXISTS ads_user_created_at_id_idx ON ads (user_id, created_at DESC, id DESC);

-- 2. A trigram index for the title filter. title ILIKE '%word%' cannot use a btree index, so every search
--    read the whole table; a GIN index on the trigrams of the title answers it from the index.
CREATE EXTENSION IF NOT EXISTS pg_trgm;
CREATE INDEX IF NOT EXISTS ads_title_trgm_idx ON ads USING gin (title gin_trgm_ops);

-- 3. Constraints that hold the rules of the API for every writer, not only for the API: a script, a
--    manual fix or another service cannot store a negative price or a photo url that is not http(s).
--    They are added NOT VALID and validated afterwards: new rows are checked at once, and validating the
--    existing ones takes a lock that does not block reads and writes, which matters on a large table.
--    The DO blocks make the file safe to run twice.
DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'ads_price_cents_non_negative') THEN
        ALTER TABLE ads ADD CONSTRAINT ads_price_cents_non_negative CHECK (price_cents >= 0) NOT VALID;
    END IF;

    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'ads_photo_url_is_http') THEN
        ALTER TABLE ads ADD CONSTRAINT ads_photo_url_is_http CHECK (photo_url ~ '^https?://') NOT VALID;
    END IF;
END
$$;

ALTER TABLE ads VALIDATE CONSTRAINT ads_price_cents_non_negative;
ALTER TABLE ads VALIDATE CONSTRAINT ads_photo_url_is_http;
