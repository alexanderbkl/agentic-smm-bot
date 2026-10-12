-- Admin-configured extra percentage charged on top of the provider cost,
-- per model (kind = text|image|video, provider = e.g. openai, xai, wan25).
CREATE TABLE IF NOT EXISTS pricing_markups (
    kind       TEXT NOT NULL,
    provider   TEXT NOT NULL,
    percent    DOUBLE PRECISION NOT NULL DEFAULT 0,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (kind, provider),
    CONSTRAINT pricing_markups_percent_check CHECK (percent >= 0 AND percent <= 1000)
);
