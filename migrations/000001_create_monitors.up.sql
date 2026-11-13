CREATE TABLE monitors(
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    url TEXT NOT NULL CHECK (length(trim(url)) > 0),
    interval_seconds INTEGER NOT NULL CHECK (interval_seconds BETWEEN 10 AND 3600),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);