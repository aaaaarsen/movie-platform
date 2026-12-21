CREATE TABLE IF NOT EXISTS movies (
    id          BIGSERIAL PRIMARY KEY,
    title       TEXT        NOT NULL CHECK (length(title) BETWEEN 1 AND 200),
    director    TEXT        NOT NULL DEFAULT '',
    year        INTEGER     NOT NULL CHECK (year BETWEEN 1888 AND 2100),
    rating      NUMERIC(3,1) CHECK (rating BETWEEN 0 AND 10),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS movies_year_idx ON movies (year);
