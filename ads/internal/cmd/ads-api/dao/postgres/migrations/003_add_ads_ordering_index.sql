-- The ad list is ordered from the newest ad to the oldest, ties broken by id, and a page starts after
-- a (created_at, id) cursor. This index serves both the ORDER BY and the cursor comparison, so
-- reading a page costs the same on the first page as on the thousandth, with no sort of the table.
CREATE INDEX CONCURRENTLY IF NOT EXISTS ads_created_at_id_idx ON ads (created_at DESC, id DESC);
