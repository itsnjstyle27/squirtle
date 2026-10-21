-- pg_trgm is a trusted extension, so the database owner may create it.
CREATE EXTENSION IF NOT EXISTS pg_trgm;

CREATE TABLE categories (
    id       TEXT PRIMARY KEY,
    name     TEXT NOT NULL,
    emoji    TEXT NOT NULL,
    position INT  NOT NULL
);

CREATE TABLE products (
    id          TEXT PRIMARY KEY,
    category_id TEXT        NOT NULL REFERENCES categories (id),
    name        TEXT        NOT NULL,
    brand       TEXT        NOT NULL,
    unit        TEXT        NOT NULL,
    price_paise BIGINT      NOT NULL CHECK (price_paise > 0),
    mrp_paise   BIGINT      NOT NULL CHECK (mrp_paise >= price_paise),
    emoji       TEXT        NOT NULL,
    active      BOOLEAN     NOT NULL DEFAULT true,
    search      TEXT GENERATED ALWAYS AS (lower(name || ' ' || brand)) STORED,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX products_category_idx ON products (category_id) WHERE active;
-- Trigram index: substring and typo-tolerant search ("bananna" finds banana).
CREATE INDEX products_search_trgm_idx ON products USING gin (search gin_trgm_ops);
