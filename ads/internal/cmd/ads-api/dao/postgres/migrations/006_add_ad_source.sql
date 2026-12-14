-- Each ad remembers how it was published, so that the limit on the ads a user can publish by hand
-- (5 per rolling 24 hours, POST /ads) ignores the ads that came through the bulk import, a separate process.
--
-- Adding a column with a constant default does not rewrite the table in PostgreSQL 11 and later: it is
-- instant, even on a large table. Ads that already exist are counted as published by hand, which is
-- what they were before the import could tag them.
ALTER TABLE ads ADD COLUMN IF NOT EXISTS source TEXT NOT NULL DEFAULT 'manual'
    CONSTRAINT ads_source_known CHECK (source IN ('manual', 'import'));

-- The quota counts the ads one user published by hand in the last 24 hours. A partial index holds only
-- those ads, so the count reads a handful of entries however many ads the user imported, and the index
-- does not grow with the import.
CREATE INDEX CONCURRENTLY IF NOT EXISTS ads_manual_owner_created_at_idx ON ads (user_id, created_at DESC) WHERE source = 'manual';

-- A deleted ad keeps its source too, so that restoring it puts it back as it was. Deleted ads that exist
-- already were published by hand, as the ads were.
ALTER TABLE deleted_ads ADD COLUMN IF NOT EXISTS source TEXT NOT NULL DEFAULT 'manual';
