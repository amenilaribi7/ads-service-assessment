-- Ledger of the bulk imports, for idempotency: an import sent again with the same key is recognised and
-- answered with its original result instead of being performed twice.
--
-- A row is inserted in the same transaction as the ads it describes, so it becomes visible only once
-- they are committed: a row that exists always has its complete list of ad ids.
CREATE TABLE IF NOT EXISTS ad_imports (
    user_id         UUID        NOT NULL,
    idempotency_key TEXT        NOT NULL,
    -- Hash of the imported ads: tells a retry (same hash) from a key reused for another import.
    fingerprint     TEXT        NOT NULL,
    ad_ids          JSONB       NOT NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    -- The key is scoped to the user: two users can never collide, and one cannot replay the other's import.
    PRIMARY KEY (user_id, idempotency_key)
);

-- Keys are only honoured for a limited time. This index makes the purge cheap:
--   DELETE FROM ad_imports WHERE created_at < now() - interval '7 days';
CREATE INDEX IF NOT EXISTS ad_imports_created_at_idx ON ad_imports (created_at);
