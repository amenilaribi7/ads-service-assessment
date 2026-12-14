-- A deleted ad is moved here instead of being erased: its id stays known, with the date of its deletion.
-- The table has the columns of ads, plus deletion_date. It has no sequence and no index beyond the key:
-- rows are only added when an ad is deleted, and read when someone needs to know what was deleted.
-- A column added to ads later is added here by the migration that adds it.
CREATE TABLE IF NOT EXISTS deleted_ads (
    id            BIGINT      PRIMARY KEY,
    title         TEXT        NOT NULL,
    price_cents   BIGINT      NOT NULL,
    photo_url     TEXT        NOT NULL,
    user_id       UUID        NOT NULL,
    created_at    TIMESTAMPTZ NOT NULL,
    deletion_date TIMESTAMPTZ NOT NULL DEFAULT now()
);
