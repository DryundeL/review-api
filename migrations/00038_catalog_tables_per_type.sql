-- +goose Up
-- Catalog split: one table per review type instead of media_objects with a type column.
-- References become a (type, id) pair. Plain foreign keys cannot point at 14 tables, so integrity
-- is kept by triggers that mirror the former keys: a reference must exist (FOR KEY SHARE, as a FK
-- check does), a work with reviews cannot be deleted, deleting a work unlinks list items.
-- Names are never qualified with a schema: everything resolves through search_path.

-- A type added through the admin API has no table here; refuse instead of losing its works.
-- +goose StatementBegin
DO $$
DECLARE
    unknown TEXT;
BEGIN
    SELECT code INTO unknown FROM review_types
    WHERE code NOT IN ('manga', 'manhwa', 'manhua', 'light_novel', 'comic', 'book', 'series', 'movie', 'dorama', 'anime_series', 'anime_movie', 'cartoon_series', 'cartoon_movie', 'game')
    ORDER BY code LIMIT 1;
    IF unknown IS NOT NULL THEN
        RAISE EXCEPTION 'unknown review type %: add its table to the migration', unknown;
    END IF;
END $$;
-- +goose StatementEnd

CREATE TABLE manga (
    id UUID PRIMARY KEY,
    title TEXT NOT NULL,
    original_title TEXT NULL,
    info JSON NOT NULL,
    poster_url TEXT NULL,
    external_source TEXT NULL,
    external_id TEXT NULL,
    created_by UUID NULL REFERENCES users (id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT manga_title_chk CHECK (char_length(title) BETWEEN 1 AND 200),
    CONSTRAINT manga_original_title_chk CHECK (original_title IS NULL OR char_length(original_title) BETWEEN 1 AND 200),
    CONSTRAINT manga_poster_chk CHECK (
        poster_url IS NULL OR (char_length(poster_url) BETWEEN 8 AND 2048 AND poster_url LIKE 'https://%')
    ),
    CONSTRAINT manga_external_pair_chk CHECK (
        (external_source IS NULL AND external_id IS NULL)
        OR (external_source IS NOT NULL AND external_id IS NOT NULL)
    ),
    CONSTRAINT manga_info_chk CHECK (
        (json_typeof(info) = 'object'
        AND json_typeof(info->'releaseStatus') = 'string'
        AND info->>'releaseStatus' IN ('announced', 'ongoing', 'completed', 'hiatus')
        AND (info->'genre' IS NULL OR json_typeof(info->'genre') = 'null'
            OR (json_typeof(info->'genre') = 'string' AND char_length(info->>'genre') BETWEEN 1 AND 100))
        AND (info->'releaseYear' IS NULL OR json_typeof(info->'releaseYear') = 'null'
            OR (json_typeof(info->'releaseYear') = 'number'
                AND info->>'releaseYear' ~ '^[0-9]{4}$'
                AND (info->>'releaseYear')::numeric BETWEEN 1800 AND 2100))) IS TRUE
    )
);
CREATE INDEX manga_created_at_idx ON manga (created_at DESC);
CREATE UNIQUE INDEX manga_external_uidx ON manga (external_source, external_id) WHERE external_source IS NOT NULL;
INSERT INTO manga (id, title, original_title, info, poster_url, external_source, external_id, created_by, created_at, updated_at)
SELECT id, title, original_title, info, poster_url, external_source, external_id, created_by, created_at, updated_at FROM media_objects WHERE type = 'manga';

CREATE TABLE manhwa (
    id UUID PRIMARY KEY,
    title TEXT NOT NULL,
    original_title TEXT NULL,
    info JSON NOT NULL,
    poster_url TEXT NULL,
    external_source TEXT NULL,
    external_id TEXT NULL,
    created_by UUID NULL REFERENCES users (id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT manhwa_title_chk CHECK (char_length(title) BETWEEN 1 AND 200),
    CONSTRAINT manhwa_original_title_chk CHECK (original_title IS NULL OR char_length(original_title) BETWEEN 1 AND 200),
    CONSTRAINT manhwa_poster_chk CHECK (
        poster_url IS NULL OR (char_length(poster_url) BETWEEN 8 AND 2048 AND poster_url LIKE 'https://%')
    ),
    CONSTRAINT manhwa_external_pair_chk CHECK (
        (external_source IS NULL AND external_id IS NULL)
        OR (external_source IS NOT NULL AND external_id IS NOT NULL)
    ),
    CONSTRAINT manhwa_info_chk CHECK (
        (json_typeof(info) = 'object'
        AND json_typeof(info->'releaseStatus') = 'string'
        AND info->>'releaseStatus' IN ('announced', 'ongoing', 'completed', 'hiatus')
        AND (info->'genre' IS NULL OR json_typeof(info->'genre') = 'null'
            OR (json_typeof(info->'genre') = 'string' AND char_length(info->>'genre') BETWEEN 1 AND 100))
        AND (info->'releaseYear' IS NULL OR json_typeof(info->'releaseYear') = 'null'
            OR (json_typeof(info->'releaseYear') = 'number'
                AND info->>'releaseYear' ~ '^[0-9]{4}$'
                AND (info->>'releaseYear')::numeric BETWEEN 1800 AND 2100))) IS TRUE
    )
);
CREATE INDEX manhwa_created_at_idx ON manhwa (created_at DESC);
CREATE UNIQUE INDEX manhwa_external_uidx ON manhwa (external_source, external_id) WHERE external_source IS NOT NULL;
INSERT INTO manhwa (id, title, original_title, info, poster_url, external_source, external_id, created_by, created_at, updated_at)
SELECT id, title, original_title, info, poster_url, external_source, external_id, created_by, created_at, updated_at FROM media_objects WHERE type = 'manhwa';

CREATE TABLE manhua (
    id UUID PRIMARY KEY,
    title TEXT NOT NULL,
    original_title TEXT NULL,
    info JSON NOT NULL,
    poster_url TEXT NULL,
    external_source TEXT NULL,
    external_id TEXT NULL,
    created_by UUID NULL REFERENCES users (id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT manhua_title_chk CHECK (char_length(title) BETWEEN 1 AND 200),
    CONSTRAINT manhua_original_title_chk CHECK (original_title IS NULL OR char_length(original_title) BETWEEN 1 AND 200),
    CONSTRAINT manhua_poster_chk CHECK (
        poster_url IS NULL OR (char_length(poster_url) BETWEEN 8 AND 2048 AND poster_url LIKE 'https://%')
    ),
    CONSTRAINT manhua_external_pair_chk CHECK (
        (external_source IS NULL AND external_id IS NULL)
        OR (external_source IS NOT NULL AND external_id IS NOT NULL)
    ),
    CONSTRAINT manhua_info_chk CHECK (
        (json_typeof(info) = 'object'
        AND json_typeof(info->'releaseStatus') = 'string'
        AND info->>'releaseStatus' IN ('announced', 'ongoing', 'completed', 'hiatus')
        AND (info->'genre' IS NULL OR json_typeof(info->'genre') = 'null'
            OR (json_typeof(info->'genre') = 'string' AND char_length(info->>'genre') BETWEEN 1 AND 100))
        AND (info->'releaseYear' IS NULL OR json_typeof(info->'releaseYear') = 'null'
            OR (json_typeof(info->'releaseYear') = 'number'
                AND info->>'releaseYear' ~ '^[0-9]{4}$'
                AND (info->>'releaseYear')::numeric BETWEEN 1800 AND 2100))) IS TRUE
    )
);
CREATE INDEX manhua_created_at_idx ON manhua (created_at DESC);
CREATE UNIQUE INDEX manhua_external_uidx ON manhua (external_source, external_id) WHERE external_source IS NOT NULL;
INSERT INTO manhua (id, title, original_title, info, poster_url, external_source, external_id, created_by, created_at, updated_at)
SELECT id, title, original_title, info, poster_url, external_source, external_id, created_by, created_at, updated_at FROM media_objects WHERE type = 'manhua';

CREATE TABLE light_novels (
    id UUID PRIMARY KEY,
    title TEXT NOT NULL,
    original_title TEXT NULL,
    info JSON NOT NULL,
    poster_url TEXT NULL,
    external_source TEXT NULL,
    external_id TEXT NULL,
    created_by UUID NULL REFERENCES users (id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT light_novels_title_chk CHECK (char_length(title) BETWEEN 1 AND 200),
    CONSTRAINT light_novels_original_title_chk CHECK (original_title IS NULL OR char_length(original_title) BETWEEN 1 AND 200),
    CONSTRAINT light_novels_poster_chk CHECK (
        poster_url IS NULL OR (char_length(poster_url) BETWEEN 8 AND 2048 AND poster_url LIKE 'https://%')
    ),
    CONSTRAINT light_novels_external_pair_chk CHECK (
        (external_source IS NULL AND external_id IS NULL)
        OR (external_source IS NOT NULL AND external_id IS NOT NULL)
    ),
    CONSTRAINT light_novels_info_chk CHECK (
        (json_typeof(info) = 'object'
        AND json_typeof(info->'releaseStatus') = 'string'
        AND info->>'releaseStatus' IN ('announced', 'ongoing', 'completed', 'hiatus')
        AND (info->'genre' IS NULL OR json_typeof(info->'genre') = 'null'
            OR (json_typeof(info->'genre') = 'string' AND char_length(info->>'genre') BETWEEN 1 AND 100))
        AND (info->'releaseYear' IS NULL OR json_typeof(info->'releaseYear') = 'null'
            OR (json_typeof(info->'releaseYear') = 'number'
                AND info->>'releaseYear' ~ '^[0-9]{4}$'
                AND (info->>'releaseYear')::numeric BETWEEN 1800 AND 2100))) IS TRUE
    )
);
CREATE INDEX light_novels_created_at_idx ON light_novels (created_at DESC);
CREATE UNIQUE INDEX light_novels_external_uidx ON light_novels (external_source, external_id) WHERE external_source IS NOT NULL;
INSERT INTO light_novels (id, title, original_title, info, poster_url, external_source, external_id, created_by, created_at, updated_at)
SELECT id, title, original_title, info, poster_url, external_source, external_id, created_by, created_at, updated_at FROM media_objects WHERE type = 'light_novel';

CREATE TABLE comics (
    id UUID PRIMARY KEY,
    title TEXT NOT NULL,
    original_title TEXT NULL,
    info JSON NOT NULL,
    poster_url TEXT NULL,
    external_source TEXT NULL,
    external_id TEXT NULL,
    created_by UUID NULL REFERENCES users (id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT comics_title_chk CHECK (char_length(title) BETWEEN 1 AND 200),
    CONSTRAINT comics_original_title_chk CHECK (original_title IS NULL OR char_length(original_title) BETWEEN 1 AND 200),
    CONSTRAINT comics_poster_chk CHECK (
        poster_url IS NULL OR (char_length(poster_url) BETWEEN 8 AND 2048 AND poster_url LIKE 'https://%')
    ),
    CONSTRAINT comics_external_pair_chk CHECK (
        (external_source IS NULL AND external_id IS NULL)
        OR (external_source IS NOT NULL AND external_id IS NOT NULL)
    ),
    CONSTRAINT comics_info_chk CHECK (
        (json_typeof(info) = 'object'
        AND json_typeof(info->'releaseStatus') = 'string'
        AND info->>'releaseStatus' IN ('announced', 'ongoing', 'completed', 'hiatus')
        AND (info->'genre' IS NULL OR json_typeof(info->'genre') = 'null'
            OR (json_typeof(info->'genre') = 'string' AND char_length(info->>'genre') BETWEEN 1 AND 100))
        AND (info->'releaseYear' IS NULL OR json_typeof(info->'releaseYear') = 'null'
            OR (json_typeof(info->'releaseYear') = 'number'
                AND info->>'releaseYear' ~ '^[0-9]{4}$'
                AND (info->>'releaseYear')::numeric BETWEEN 1800 AND 2100))) IS TRUE
    )
);
CREATE INDEX comics_created_at_idx ON comics (created_at DESC);
CREATE UNIQUE INDEX comics_external_uidx ON comics (external_source, external_id) WHERE external_source IS NOT NULL;
INSERT INTO comics (id, title, original_title, info, poster_url, external_source, external_id, created_by, created_at, updated_at)
SELECT id, title, original_title, info, poster_url, external_source, external_id, created_by, created_at, updated_at FROM media_objects WHERE type = 'comic';

CREATE TABLE books (
    id UUID PRIMARY KEY,
    title TEXT NOT NULL,
    original_title TEXT NULL,
    info JSON NOT NULL,
    poster_url TEXT NULL,
    external_source TEXT NULL,
    external_id TEXT NULL,
    created_by UUID NULL REFERENCES users (id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT books_title_chk CHECK (char_length(title) BETWEEN 1 AND 200),
    CONSTRAINT books_original_title_chk CHECK (original_title IS NULL OR char_length(original_title) BETWEEN 1 AND 200),
    CONSTRAINT books_poster_chk CHECK (
        poster_url IS NULL OR (char_length(poster_url) BETWEEN 8 AND 2048 AND poster_url LIKE 'https://%')
    ),
    CONSTRAINT books_external_pair_chk CHECK (
        (external_source IS NULL AND external_id IS NULL)
        OR (external_source IS NOT NULL AND external_id IS NOT NULL)
    ),
    CONSTRAINT books_info_chk CHECK (
        (json_typeof(info) = 'object'
        AND json_typeof(info->'releaseStatus') = 'string'
        AND info->>'releaseStatus' IN ('announced', 'ongoing', 'completed', 'hiatus')
        AND (info->'genre' IS NULL OR json_typeof(info->'genre') = 'null'
            OR (json_typeof(info->'genre') = 'string' AND char_length(info->>'genre') BETWEEN 1 AND 100))
        AND (info->'releaseYear' IS NULL OR json_typeof(info->'releaseYear') = 'null'
            OR (json_typeof(info->'releaseYear') = 'number'
                AND info->>'releaseYear' ~ '^[0-9]{4}$'
                AND (info->>'releaseYear')::numeric BETWEEN 1800 AND 2100))) IS TRUE
    )
);
CREATE INDEX books_created_at_idx ON books (created_at DESC);
CREATE UNIQUE INDEX books_external_uidx ON books (external_source, external_id) WHERE external_source IS NOT NULL;
INSERT INTO books (id, title, original_title, info, poster_url, external_source, external_id, created_by, created_at, updated_at)
SELECT id, title, original_title, info, poster_url, external_source, external_id, created_by, created_at, updated_at FROM media_objects WHERE type = 'book';

CREATE TABLE series (
    id UUID PRIMARY KEY,
    title TEXT NOT NULL,
    original_title TEXT NULL,
    info JSON NOT NULL,
    poster_url TEXT NULL,
    external_source TEXT NULL,
    external_id TEXT NULL,
    created_by UUID NULL REFERENCES users (id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT series_title_chk CHECK (char_length(title) BETWEEN 1 AND 200),
    CONSTRAINT series_original_title_chk CHECK (original_title IS NULL OR char_length(original_title) BETWEEN 1 AND 200),
    CONSTRAINT series_poster_chk CHECK (
        poster_url IS NULL OR (char_length(poster_url) BETWEEN 8 AND 2048 AND poster_url LIKE 'https://%')
    ),
    CONSTRAINT series_external_pair_chk CHECK (
        (external_source IS NULL AND external_id IS NULL)
        OR (external_source IS NOT NULL AND external_id IS NOT NULL)
    ),
    CONSTRAINT series_info_chk CHECK (
        (json_typeof(info) = 'object'
        AND json_typeof(info->'releaseStatus') = 'string'
        AND info->>'releaseStatus' IN ('announced', 'ongoing', 'completed', 'hiatus')
        AND (info->'genre' IS NULL OR json_typeof(info->'genre') = 'null'
            OR (json_typeof(info->'genre') = 'string' AND char_length(info->>'genre') BETWEEN 1 AND 100))
        AND (info->'releaseYear' IS NULL OR json_typeof(info->'releaseYear') = 'null'
            OR (json_typeof(info->'releaseYear') = 'number'
                AND info->>'releaseYear' ~ '^[0-9]{4}$'
                AND (info->>'releaseYear')::numeric BETWEEN 1800 AND 2100))) IS TRUE
    )
);
CREATE INDEX series_created_at_idx ON series (created_at DESC);
CREATE UNIQUE INDEX series_external_uidx ON series (external_source, external_id) WHERE external_source IS NOT NULL;
INSERT INTO series (id, title, original_title, info, poster_url, external_source, external_id, created_by, created_at, updated_at)
SELECT id, title, original_title, info, poster_url, external_source, external_id, created_by, created_at, updated_at FROM media_objects WHERE type = 'series';

CREATE TABLE movies (
    id UUID PRIMARY KEY,
    title TEXT NOT NULL,
    original_title TEXT NULL,
    info JSON NOT NULL,
    poster_url TEXT NULL,
    external_source TEXT NULL,
    external_id TEXT NULL,
    created_by UUID NULL REFERENCES users (id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT movies_title_chk CHECK (char_length(title) BETWEEN 1 AND 200),
    CONSTRAINT movies_original_title_chk CHECK (original_title IS NULL OR char_length(original_title) BETWEEN 1 AND 200),
    CONSTRAINT movies_poster_chk CHECK (
        poster_url IS NULL OR (char_length(poster_url) BETWEEN 8 AND 2048 AND poster_url LIKE 'https://%')
    ),
    CONSTRAINT movies_external_pair_chk CHECK (
        (external_source IS NULL AND external_id IS NULL)
        OR (external_source IS NOT NULL AND external_id IS NOT NULL)
    ),
    CONSTRAINT movies_info_chk CHECK (
        (json_typeof(info) = 'object'
        AND json_typeof(info->'releaseStatus') = 'string'
        AND info->>'releaseStatus' IN ('announced', 'ongoing', 'completed', 'hiatus')
        AND (info->'genre' IS NULL OR json_typeof(info->'genre') = 'null'
            OR (json_typeof(info->'genre') = 'string' AND char_length(info->>'genre') BETWEEN 1 AND 100))
        AND (info->'releaseYear' IS NULL OR json_typeof(info->'releaseYear') = 'null'
            OR (json_typeof(info->'releaseYear') = 'number'
                AND info->>'releaseYear' ~ '^[0-9]{4}$'
                AND (info->>'releaseYear')::numeric BETWEEN 1800 AND 2100))) IS TRUE
    )
);
CREATE INDEX movies_created_at_idx ON movies (created_at DESC);
CREATE UNIQUE INDEX movies_external_uidx ON movies (external_source, external_id) WHERE external_source IS NOT NULL;
INSERT INTO movies (id, title, original_title, info, poster_url, external_source, external_id, created_by, created_at, updated_at)
SELECT id, title, original_title, info, poster_url, external_source, external_id, created_by, created_at, updated_at FROM media_objects WHERE type = 'movie';

CREATE TABLE doramas (
    id UUID PRIMARY KEY,
    title TEXT NOT NULL,
    original_title TEXT NULL,
    info JSON NOT NULL,
    poster_url TEXT NULL,
    external_source TEXT NULL,
    external_id TEXT NULL,
    created_by UUID NULL REFERENCES users (id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT doramas_title_chk CHECK (char_length(title) BETWEEN 1 AND 200),
    CONSTRAINT doramas_original_title_chk CHECK (original_title IS NULL OR char_length(original_title) BETWEEN 1 AND 200),
    CONSTRAINT doramas_poster_chk CHECK (
        poster_url IS NULL OR (char_length(poster_url) BETWEEN 8 AND 2048 AND poster_url LIKE 'https://%')
    ),
    CONSTRAINT doramas_external_pair_chk CHECK (
        (external_source IS NULL AND external_id IS NULL)
        OR (external_source IS NOT NULL AND external_id IS NOT NULL)
    ),
    CONSTRAINT doramas_info_chk CHECK (
        (json_typeof(info) = 'object'
        AND json_typeof(info->'releaseStatus') = 'string'
        AND info->>'releaseStatus' IN ('announced', 'ongoing', 'completed', 'hiatus')
        AND (info->'genre' IS NULL OR json_typeof(info->'genre') = 'null'
            OR (json_typeof(info->'genre') = 'string' AND char_length(info->>'genre') BETWEEN 1 AND 100))
        AND (info->'releaseYear' IS NULL OR json_typeof(info->'releaseYear') = 'null'
            OR (json_typeof(info->'releaseYear') = 'number'
                AND info->>'releaseYear' ~ '^[0-9]{4}$'
                AND (info->>'releaseYear')::numeric BETWEEN 1800 AND 2100))) IS TRUE
    )
);
CREATE INDEX doramas_created_at_idx ON doramas (created_at DESC);
CREATE UNIQUE INDEX doramas_external_uidx ON doramas (external_source, external_id) WHERE external_source IS NOT NULL;
INSERT INTO doramas (id, title, original_title, info, poster_url, external_source, external_id, created_by, created_at, updated_at)
SELECT id, title, original_title, info, poster_url, external_source, external_id, created_by, created_at, updated_at FROM media_objects WHERE type = 'dorama';

CREATE TABLE anime_series (
    id UUID PRIMARY KEY,
    title TEXT NOT NULL,
    original_title TEXT NULL,
    info JSON NOT NULL,
    poster_url TEXT NULL,
    external_source TEXT NULL,
    external_id TEXT NULL,
    created_by UUID NULL REFERENCES users (id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT anime_series_title_chk CHECK (char_length(title) BETWEEN 1 AND 200),
    CONSTRAINT anime_series_original_title_chk CHECK (original_title IS NULL OR char_length(original_title) BETWEEN 1 AND 200),
    CONSTRAINT anime_series_poster_chk CHECK (
        poster_url IS NULL OR (char_length(poster_url) BETWEEN 8 AND 2048 AND poster_url LIKE 'https://%')
    ),
    CONSTRAINT anime_series_external_pair_chk CHECK (
        (external_source IS NULL AND external_id IS NULL)
        OR (external_source IS NOT NULL AND external_id IS NOT NULL)
    ),
    CONSTRAINT anime_series_info_chk CHECK (
        (json_typeof(info) = 'object'
        AND json_typeof(info->'releaseStatus') = 'string'
        AND info->>'releaseStatus' IN ('announced', 'ongoing', 'completed', 'hiatus')
        AND (info->'genre' IS NULL OR json_typeof(info->'genre') = 'null'
            OR (json_typeof(info->'genre') = 'string' AND char_length(info->>'genre') BETWEEN 1 AND 100))
        AND (info->'releaseYear' IS NULL OR json_typeof(info->'releaseYear') = 'null'
            OR (json_typeof(info->'releaseYear') = 'number'
                AND info->>'releaseYear' ~ '^[0-9]{4}$'
                AND (info->>'releaseYear')::numeric BETWEEN 1800 AND 2100))) IS TRUE
    )
);
CREATE INDEX anime_series_created_at_idx ON anime_series (created_at DESC);
CREATE UNIQUE INDEX anime_series_external_uidx ON anime_series (external_source, external_id) WHERE external_source IS NOT NULL;
INSERT INTO anime_series (id, title, original_title, info, poster_url, external_source, external_id, created_by, created_at, updated_at)
SELECT id, title, original_title, info, poster_url, external_source, external_id, created_by, created_at, updated_at FROM media_objects WHERE type = 'anime_series';

CREATE TABLE anime_movies (
    id UUID PRIMARY KEY,
    title TEXT NOT NULL,
    original_title TEXT NULL,
    info JSON NOT NULL,
    poster_url TEXT NULL,
    external_source TEXT NULL,
    external_id TEXT NULL,
    created_by UUID NULL REFERENCES users (id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT anime_movies_title_chk CHECK (char_length(title) BETWEEN 1 AND 200),
    CONSTRAINT anime_movies_original_title_chk CHECK (original_title IS NULL OR char_length(original_title) BETWEEN 1 AND 200),
    CONSTRAINT anime_movies_poster_chk CHECK (
        poster_url IS NULL OR (char_length(poster_url) BETWEEN 8 AND 2048 AND poster_url LIKE 'https://%')
    ),
    CONSTRAINT anime_movies_external_pair_chk CHECK (
        (external_source IS NULL AND external_id IS NULL)
        OR (external_source IS NOT NULL AND external_id IS NOT NULL)
    ),
    CONSTRAINT anime_movies_info_chk CHECK (
        (json_typeof(info) = 'object'
        AND json_typeof(info->'releaseStatus') = 'string'
        AND info->>'releaseStatus' IN ('announced', 'ongoing', 'completed', 'hiatus')
        AND (info->'genre' IS NULL OR json_typeof(info->'genre') = 'null'
            OR (json_typeof(info->'genre') = 'string' AND char_length(info->>'genre') BETWEEN 1 AND 100))
        AND (info->'releaseYear' IS NULL OR json_typeof(info->'releaseYear') = 'null'
            OR (json_typeof(info->'releaseYear') = 'number'
                AND info->>'releaseYear' ~ '^[0-9]{4}$'
                AND (info->>'releaseYear')::numeric BETWEEN 1800 AND 2100))) IS TRUE
    )
);
CREATE INDEX anime_movies_created_at_idx ON anime_movies (created_at DESC);
CREATE UNIQUE INDEX anime_movies_external_uidx ON anime_movies (external_source, external_id) WHERE external_source IS NOT NULL;
INSERT INTO anime_movies (id, title, original_title, info, poster_url, external_source, external_id, created_by, created_at, updated_at)
SELECT id, title, original_title, info, poster_url, external_source, external_id, created_by, created_at, updated_at FROM media_objects WHERE type = 'anime_movie';

CREATE TABLE cartoon_series (
    id UUID PRIMARY KEY,
    title TEXT NOT NULL,
    original_title TEXT NULL,
    info JSON NOT NULL,
    poster_url TEXT NULL,
    external_source TEXT NULL,
    external_id TEXT NULL,
    created_by UUID NULL REFERENCES users (id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT cartoon_series_title_chk CHECK (char_length(title) BETWEEN 1 AND 200),
    CONSTRAINT cartoon_series_original_title_chk CHECK (original_title IS NULL OR char_length(original_title) BETWEEN 1 AND 200),
    CONSTRAINT cartoon_series_poster_chk CHECK (
        poster_url IS NULL OR (char_length(poster_url) BETWEEN 8 AND 2048 AND poster_url LIKE 'https://%')
    ),
    CONSTRAINT cartoon_series_external_pair_chk CHECK (
        (external_source IS NULL AND external_id IS NULL)
        OR (external_source IS NOT NULL AND external_id IS NOT NULL)
    ),
    CONSTRAINT cartoon_series_info_chk CHECK (
        (json_typeof(info) = 'object'
        AND json_typeof(info->'releaseStatus') = 'string'
        AND info->>'releaseStatus' IN ('announced', 'ongoing', 'completed', 'hiatus')
        AND (info->'genre' IS NULL OR json_typeof(info->'genre') = 'null'
            OR (json_typeof(info->'genre') = 'string' AND char_length(info->>'genre') BETWEEN 1 AND 100))
        AND (info->'releaseYear' IS NULL OR json_typeof(info->'releaseYear') = 'null'
            OR (json_typeof(info->'releaseYear') = 'number'
                AND info->>'releaseYear' ~ '^[0-9]{4}$'
                AND (info->>'releaseYear')::numeric BETWEEN 1800 AND 2100))) IS TRUE
    )
);
CREATE INDEX cartoon_series_created_at_idx ON cartoon_series (created_at DESC);
CREATE UNIQUE INDEX cartoon_series_external_uidx ON cartoon_series (external_source, external_id) WHERE external_source IS NOT NULL;
INSERT INTO cartoon_series (id, title, original_title, info, poster_url, external_source, external_id, created_by, created_at, updated_at)
SELECT id, title, original_title, info, poster_url, external_source, external_id, created_by, created_at, updated_at FROM media_objects WHERE type = 'cartoon_series';

CREATE TABLE cartoon_movies (
    id UUID PRIMARY KEY,
    title TEXT NOT NULL,
    original_title TEXT NULL,
    info JSON NOT NULL,
    poster_url TEXT NULL,
    external_source TEXT NULL,
    external_id TEXT NULL,
    created_by UUID NULL REFERENCES users (id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT cartoon_movies_title_chk CHECK (char_length(title) BETWEEN 1 AND 200),
    CONSTRAINT cartoon_movies_original_title_chk CHECK (original_title IS NULL OR char_length(original_title) BETWEEN 1 AND 200),
    CONSTRAINT cartoon_movies_poster_chk CHECK (
        poster_url IS NULL OR (char_length(poster_url) BETWEEN 8 AND 2048 AND poster_url LIKE 'https://%')
    ),
    CONSTRAINT cartoon_movies_external_pair_chk CHECK (
        (external_source IS NULL AND external_id IS NULL)
        OR (external_source IS NOT NULL AND external_id IS NOT NULL)
    ),
    CONSTRAINT cartoon_movies_info_chk CHECK (
        (json_typeof(info) = 'object'
        AND json_typeof(info->'releaseStatus') = 'string'
        AND info->>'releaseStatus' IN ('announced', 'ongoing', 'completed', 'hiatus')
        AND (info->'genre' IS NULL OR json_typeof(info->'genre') = 'null'
            OR (json_typeof(info->'genre') = 'string' AND char_length(info->>'genre') BETWEEN 1 AND 100))
        AND (info->'releaseYear' IS NULL OR json_typeof(info->'releaseYear') = 'null'
            OR (json_typeof(info->'releaseYear') = 'number'
                AND info->>'releaseYear' ~ '^[0-9]{4}$'
                AND (info->>'releaseYear')::numeric BETWEEN 1800 AND 2100))) IS TRUE
    )
);
CREATE INDEX cartoon_movies_created_at_idx ON cartoon_movies (created_at DESC);
CREATE UNIQUE INDEX cartoon_movies_external_uidx ON cartoon_movies (external_source, external_id) WHERE external_source IS NOT NULL;
INSERT INTO cartoon_movies (id, title, original_title, info, poster_url, external_source, external_id, created_by, created_at, updated_at)
SELECT id, title, original_title, info, poster_url, external_source, external_id, created_by, created_at, updated_at FROM media_objects WHERE type = 'cartoon_movie';

CREATE TABLE games (
    id UUID PRIMARY KEY,
    title TEXT NOT NULL,
    original_title TEXT NULL,
    info JSON NOT NULL,
    poster_url TEXT NULL,
    external_source TEXT NULL,
    external_id TEXT NULL,
    created_by UUID NULL REFERENCES users (id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT games_title_chk CHECK (char_length(title) BETWEEN 1 AND 200),
    CONSTRAINT games_original_title_chk CHECK (original_title IS NULL OR char_length(original_title) BETWEEN 1 AND 200),
    CONSTRAINT games_poster_chk CHECK (
        poster_url IS NULL OR (char_length(poster_url) BETWEEN 8 AND 2048 AND poster_url LIKE 'https://%')
    ),
    CONSTRAINT games_external_pair_chk CHECK (
        (external_source IS NULL AND external_id IS NULL)
        OR (external_source IS NOT NULL AND external_id IS NOT NULL)
    ),
    CONSTRAINT games_info_chk CHECK (
        (json_typeof(info) = 'object'
        AND json_typeof(info->'releaseStatus') = 'string'
        AND info->>'releaseStatus' IN ('announced', 'ongoing', 'completed', 'hiatus')
        AND (info->'genre' IS NULL OR json_typeof(info->'genre') = 'null'
            OR (json_typeof(info->'genre') = 'string' AND char_length(info->>'genre') BETWEEN 1 AND 100))
        AND (info->'releaseYear' IS NULL OR json_typeof(info->'releaseYear') = 'null'
            OR (json_typeof(info->'releaseYear') = 'number'
                AND info->>'releaseYear' ~ '^[0-9]{4}$'
                AND (info->>'releaseYear')::numeric BETWEEN 1800 AND 2100))) IS TRUE
    )
);
CREATE INDEX games_created_at_idx ON games (created_at DESC);
CREATE UNIQUE INDEX games_external_uidx ON games (external_source, external_id) WHERE external_source IS NOT NULL;
INSERT INTO games (id, title, original_title, info, poster_url, external_source, external_id, created_by, created_at, updated_at)
SELECT id, title, original_title, info, poster_url, external_source, external_id, created_by, created_at, updated_at FROM media_objects WHERE type = 'game';

-- References: (reviewable_type, reviewable_id) replaces media_object_id.
ALTER TABLE reviews
    ADD COLUMN reviewable_type TEXT NULL REFERENCES review_types (code),
    ADD COLUMN reviewable_id UUID NULL;
UPDATE reviews r SET reviewable_type = m.type, reviewable_id = m.id
FROM media_objects m WHERE m.id = r.media_object_id;
ALTER TABLE reviews
    ALTER COLUMN reviewable_type SET NOT NULL,
    ALTER COLUMN reviewable_id SET NOT NULL;
DROP INDEX reviews_author_media_uidx;
DROP INDEX reviews_media_created_idx;
DROP INDEX reviews_media_likes_idx;
ALTER TABLE reviews DROP COLUMN media_object_id;
CREATE UNIQUE INDEX reviews_author_reviewable_uidx ON reviews (author_id, reviewable_type, reviewable_id);
CREATE INDEX reviews_reviewable_created_idx ON reviews (reviewable_type, reviewable_id, created_at DESC);
CREATE INDEX reviews_reviewable_likes_idx
    ON reviews (reviewable_type, reviewable_id, likes_count DESC, created_at DESC, id DESC)
    WHERE status = 'published';

ALTER TABLE list_template_items
    ADD COLUMN reviewable_type TEXT NULL REFERENCES review_types (code),
    ADD COLUMN reviewable_id UUID NULL,
    ADD CONSTRAINT list_template_items_reviewable_pair_chk CHECK ((reviewable_type IS NULL) = (reviewable_id IS NULL));
UPDATE list_template_items i SET reviewable_type = m.type, reviewable_id = m.id
FROM media_objects m WHERE m.id = i.media_object_id;

ALTER TABLE list_template_version_items
    ADD COLUMN reviewable_type TEXT NULL REFERENCES review_types (code),
    ADD COLUMN reviewable_id UUID NULL,
    ADD CONSTRAINT list_template_version_items_reviewable_pair_chk CHECK ((reviewable_type IS NULL) = (reviewable_id IS NULL));
UPDATE list_template_version_items i SET reviewable_type = m.type, reviewable_id = m.id
FROM media_objects m WHERE m.id = i.media_object_id;

DROP INDEX list_template_items_work_uidx;
ALTER TABLE list_template_items DROP COLUMN media_object_id;
ALTER TABLE list_template_version_items DROP COLUMN media_object_id;
-- A catalog work appears at most once per template.
CREATE UNIQUE INDEX list_template_items_reviewable_uidx ON list_template_items (template_id, reviewable_type, reviewable_id)
    WHERE reviewable_id IS NOT NULL;

-- Locks the work like a FK check does (FOR KEY SHARE) so a concurrent delete waits for the
-- referencing transaction. Static SQL per type: the table name never comes from input.
-- Returns false when the work does not exist or the type has no table.
-- +goose StatementBegin
CREATE FUNCTION catalog_item_lock(p_type TEXT, p_id UUID) RETURNS BOOLEAN
LANGUAGE plpgsql AS $$
BEGIN
    CASE p_type
        WHEN 'manga' THEN PERFORM 1 FROM manga WHERE id = p_id FOR KEY SHARE;
        WHEN 'manhwa' THEN PERFORM 1 FROM manhwa WHERE id = p_id FOR KEY SHARE;
        WHEN 'manhua' THEN PERFORM 1 FROM manhua WHERE id = p_id FOR KEY SHARE;
        WHEN 'light_novel' THEN PERFORM 1 FROM light_novels WHERE id = p_id FOR KEY SHARE;
        WHEN 'comic' THEN PERFORM 1 FROM comics WHERE id = p_id FOR KEY SHARE;
        WHEN 'book' THEN PERFORM 1 FROM books WHERE id = p_id FOR KEY SHARE;
        WHEN 'series' THEN PERFORM 1 FROM series WHERE id = p_id FOR KEY SHARE;
        WHEN 'movie' THEN PERFORM 1 FROM movies WHERE id = p_id FOR KEY SHARE;
        WHEN 'dorama' THEN PERFORM 1 FROM doramas WHERE id = p_id FOR KEY SHARE;
        WHEN 'anime_series' THEN PERFORM 1 FROM anime_series WHERE id = p_id FOR KEY SHARE;
        WHEN 'anime_movie' THEN PERFORM 1 FROM anime_movies WHERE id = p_id FOR KEY SHARE;
        WHEN 'cartoon_series' THEN PERFORM 1 FROM cartoon_series WHERE id = p_id FOR KEY SHARE;
        WHEN 'cartoon_movie' THEN PERFORM 1 FROM cartoon_movies WHERE id = p_id FOR KEY SHARE;
        WHEN 'game' THEN PERFORM 1 FROM games WHERE id = p_id FOR KEY SHARE;
        ELSE RETURN FALSE;
    END CASE;
    RETURN FOUND;
END $$;
-- +goose StatementEnd

-- Referencing rows: the pair must point to an existing work of its own type.
-- +goose StatementBegin
CREATE FUNCTION catalog_reviewable_check() RETURNS TRIGGER
LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.reviewable_type IS NOT NULL AND NEW.reviewable_id IS NOT NULL
        AND NOT catalog_item_lock(NEW.reviewable_type, NEW.reviewable_id) THEN
        RAISE EXCEPTION 'catalog item (%, %) does not exist', NEW.reviewable_type, NEW.reviewable_id
            USING ERRCODE = '23503', CONSTRAINT = TG_TABLE_NAME || '_reviewable_fkey';
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd

-- Catalog rows. TG_ARGV[0] is the type code of the table.
-- +goose StatementBegin
CREATE FUNCTION catalog_item_restrict_reviews() RETURNS TRIGGER
LANGUAGE plpgsql AS $$
BEGIN
    IF EXISTS (SELECT 1 FROM reviews WHERE reviewable_type = TG_ARGV[0] AND reviewable_id = OLD.id) THEN
        RAISE EXCEPTION 'catalog item (%, %) has reviews', TG_ARGV[0], OLD.id
            USING ERRCODE = '23503', CONSTRAINT = 'catalog_item_reviews_fkey';
    END IF;
    RETURN OLD;
END $$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION catalog_item_unlink_lists() RETURNS TRIGGER
LANGUAGE plpgsql AS $$
BEGIN
    UPDATE list_template_items SET reviewable_type = NULL, reviewable_id = NULL
    WHERE reviewable_type = TG_ARGV[0] AND reviewable_id = OLD.id;
    UPDATE list_template_version_items SET reviewable_type = NULL, reviewable_id = NULL
    WHERE reviewable_type = TG_ARGV[0] AND reviewable_id = OLD.id;
    RETURN NULL;
END $$;
-- +goose StatementEnd

-- References are not cascaded, so the id of a work never changes.
-- +goose StatementBegin
CREATE FUNCTION catalog_item_id_immutable() RETURNS TRIGGER
LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.id IS DISTINCT FROM OLD.id THEN
        RAISE EXCEPTION 'catalog item id cannot change'
            USING ERRCODE = '23514', CONSTRAINT = TG_TABLE_NAME || '_id_immutable';
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd

CREATE TRIGGER reviews_reviewable_check BEFORE INSERT OR UPDATE OF reviewable_type, reviewable_id ON reviews
    FOR EACH ROW EXECUTE FUNCTION catalog_reviewable_check();
CREATE TRIGGER list_template_items_reviewable_check BEFORE INSERT OR UPDATE OF reviewable_type, reviewable_id ON list_template_items
    FOR EACH ROW EXECUTE FUNCTION catalog_reviewable_check();
CREATE TRIGGER list_template_version_items_reviewable_check BEFORE INSERT OR UPDATE OF reviewable_type, reviewable_id ON list_template_version_items
    FOR EACH ROW EXECUTE FUNCTION catalog_reviewable_check();

CREATE TRIGGER manga_restrict_reviews BEFORE DELETE ON manga
    FOR EACH ROW EXECUTE FUNCTION catalog_item_restrict_reviews('manga');
CREATE TRIGGER manga_unlink_lists AFTER DELETE ON manga
    FOR EACH ROW EXECUTE FUNCTION catalog_item_unlink_lists('manga');
CREATE TRIGGER manga_id_immutable BEFORE UPDATE OF id ON manga
    FOR EACH ROW EXECUTE FUNCTION catalog_item_id_immutable();
CREATE TRIGGER manhwa_restrict_reviews BEFORE DELETE ON manhwa
    FOR EACH ROW EXECUTE FUNCTION catalog_item_restrict_reviews('manhwa');
CREATE TRIGGER manhwa_unlink_lists AFTER DELETE ON manhwa
    FOR EACH ROW EXECUTE FUNCTION catalog_item_unlink_lists('manhwa');
CREATE TRIGGER manhwa_id_immutable BEFORE UPDATE OF id ON manhwa
    FOR EACH ROW EXECUTE FUNCTION catalog_item_id_immutable();
CREATE TRIGGER manhua_restrict_reviews BEFORE DELETE ON manhua
    FOR EACH ROW EXECUTE FUNCTION catalog_item_restrict_reviews('manhua');
CREATE TRIGGER manhua_unlink_lists AFTER DELETE ON manhua
    FOR EACH ROW EXECUTE FUNCTION catalog_item_unlink_lists('manhua');
CREATE TRIGGER manhua_id_immutable BEFORE UPDATE OF id ON manhua
    FOR EACH ROW EXECUTE FUNCTION catalog_item_id_immutable();
CREATE TRIGGER light_novels_restrict_reviews BEFORE DELETE ON light_novels
    FOR EACH ROW EXECUTE FUNCTION catalog_item_restrict_reviews('light_novel');
CREATE TRIGGER light_novels_unlink_lists AFTER DELETE ON light_novels
    FOR EACH ROW EXECUTE FUNCTION catalog_item_unlink_lists('light_novel');
CREATE TRIGGER light_novels_id_immutable BEFORE UPDATE OF id ON light_novels
    FOR EACH ROW EXECUTE FUNCTION catalog_item_id_immutable();
CREATE TRIGGER comics_restrict_reviews BEFORE DELETE ON comics
    FOR EACH ROW EXECUTE FUNCTION catalog_item_restrict_reviews('comic');
CREATE TRIGGER comics_unlink_lists AFTER DELETE ON comics
    FOR EACH ROW EXECUTE FUNCTION catalog_item_unlink_lists('comic');
CREATE TRIGGER comics_id_immutable BEFORE UPDATE OF id ON comics
    FOR EACH ROW EXECUTE FUNCTION catalog_item_id_immutable();
CREATE TRIGGER books_restrict_reviews BEFORE DELETE ON books
    FOR EACH ROW EXECUTE FUNCTION catalog_item_restrict_reviews('book');
CREATE TRIGGER books_unlink_lists AFTER DELETE ON books
    FOR EACH ROW EXECUTE FUNCTION catalog_item_unlink_lists('book');
CREATE TRIGGER books_id_immutable BEFORE UPDATE OF id ON books
    FOR EACH ROW EXECUTE FUNCTION catalog_item_id_immutable();
CREATE TRIGGER series_restrict_reviews BEFORE DELETE ON series
    FOR EACH ROW EXECUTE FUNCTION catalog_item_restrict_reviews('series');
CREATE TRIGGER series_unlink_lists AFTER DELETE ON series
    FOR EACH ROW EXECUTE FUNCTION catalog_item_unlink_lists('series');
CREATE TRIGGER series_id_immutable BEFORE UPDATE OF id ON series
    FOR EACH ROW EXECUTE FUNCTION catalog_item_id_immutable();
CREATE TRIGGER movies_restrict_reviews BEFORE DELETE ON movies
    FOR EACH ROW EXECUTE FUNCTION catalog_item_restrict_reviews('movie');
CREATE TRIGGER movies_unlink_lists AFTER DELETE ON movies
    FOR EACH ROW EXECUTE FUNCTION catalog_item_unlink_lists('movie');
CREATE TRIGGER movies_id_immutable BEFORE UPDATE OF id ON movies
    FOR EACH ROW EXECUTE FUNCTION catalog_item_id_immutable();
CREATE TRIGGER doramas_restrict_reviews BEFORE DELETE ON doramas
    FOR EACH ROW EXECUTE FUNCTION catalog_item_restrict_reviews('dorama');
CREATE TRIGGER doramas_unlink_lists AFTER DELETE ON doramas
    FOR EACH ROW EXECUTE FUNCTION catalog_item_unlink_lists('dorama');
CREATE TRIGGER doramas_id_immutable BEFORE UPDATE OF id ON doramas
    FOR EACH ROW EXECUTE FUNCTION catalog_item_id_immutable();
CREATE TRIGGER anime_series_restrict_reviews BEFORE DELETE ON anime_series
    FOR EACH ROW EXECUTE FUNCTION catalog_item_restrict_reviews('anime_series');
CREATE TRIGGER anime_series_unlink_lists AFTER DELETE ON anime_series
    FOR EACH ROW EXECUTE FUNCTION catalog_item_unlink_lists('anime_series');
CREATE TRIGGER anime_series_id_immutable BEFORE UPDATE OF id ON anime_series
    FOR EACH ROW EXECUTE FUNCTION catalog_item_id_immutable();
CREATE TRIGGER anime_movies_restrict_reviews BEFORE DELETE ON anime_movies
    FOR EACH ROW EXECUTE FUNCTION catalog_item_restrict_reviews('anime_movie');
CREATE TRIGGER anime_movies_unlink_lists AFTER DELETE ON anime_movies
    FOR EACH ROW EXECUTE FUNCTION catalog_item_unlink_lists('anime_movie');
CREATE TRIGGER anime_movies_id_immutable BEFORE UPDATE OF id ON anime_movies
    FOR EACH ROW EXECUTE FUNCTION catalog_item_id_immutable();
CREATE TRIGGER cartoon_series_restrict_reviews BEFORE DELETE ON cartoon_series
    FOR EACH ROW EXECUTE FUNCTION catalog_item_restrict_reviews('cartoon_series');
CREATE TRIGGER cartoon_series_unlink_lists AFTER DELETE ON cartoon_series
    FOR EACH ROW EXECUTE FUNCTION catalog_item_unlink_lists('cartoon_series');
CREATE TRIGGER cartoon_series_id_immutable BEFORE UPDATE OF id ON cartoon_series
    FOR EACH ROW EXECUTE FUNCTION catalog_item_id_immutable();
CREATE TRIGGER cartoon_movies_restrict_reviews BEFORE DELETE ON cartoon_movies
    FOR EACH ROW EXECUTE FUNCTION catalog_item_restrict_reviews('cartoon_movie');
CREATE TRIGGER cartoon_movies_unlink_lists AFTER DELETE ON cartoon_movies
    FOR EACH ROW EXECUTE FUNCTION catalog_item_unlink_lists('cartoon_movie');
CREATE TRIGGER cartoon_movies_id_immutable BEFORE UPDATE OF id ON cartoon_movies
    FOR EACH ROW EXECUTE FUNCTION catalog_item_id_immutable();
CREATE TRIGGER games_restrict_reviews BEFORE DELETE ON games
    FOR EACH ROW EXECUTE FUNCTION catalog_item_restrict_reviews('game');
CREATE TRIGGER games_unlink_lists AFTER DELETE ON games
    FOR EACH ROW EXECUTE FUNCTION catalog_item_unlink_lists('game');
CREATE TRIGGER games_id_immutable BEFORE UPDATE OF id ON games
    FOR EACH ROW EXECUTE FUNCTION catalog_item_id_immutable();

CREATE VIEW catalog_items AS
SELECT 'manga'::TEXT AS type, id, title, original_title, info, poster_url, external_source, external_id, created_by, created_at FROM manga
UNION ALL
SELECT 'manhwa'::TEXT AS type, id, title, original_title, info, poster_url, external_source, external_id, created_by, created_at FROM manhwa
UNION ALL
SELECT 'manhua'::TEXT AS type, id, title, original_title, info, poster_url, external_source, external_id, created_by, created_at FROM manhua
UNION ALL
SELECT 'light_novel'::TEXT AS type, id, title, original_title, info, poster_url, external_source, external_id, created_by, created_at FROM light_novels
UNION ALL
SELECT 'comic'::TEXT AS type, id, title, original_title, info, poster_url, external_source, external_id, created_by, created_at FROM comics
UNION ALL
SELECT 'book'::TEXT AS type, id, title, original_title, info, poster_url, external_source, external_id, created_by, created_at FROM books
UNION ALL
SELECT 'series'::TEXT AS type, id, title, original_title, info, poster_url, external_source, external_id, created_by, created_at FROM series
UNION ALL
SELECT 'movie'::TEXT AS type, id, title, original_title, info, poster_url, external_source, external_id, created_by, created_at FROM movies
UNION ALL
SELECT 'dorama'::TEXT AS type, id, title, original_title, info, poster_url, external_source, external_id, created_by, created_at FROM doramas
UNION ALL
SELECT 'anime_series'::TEXT AS type, id, title, original_title, info, poster_url, external_source, external_id, created_by, created_at FROM anime_series
UNION ALL
SELECT 'anime_movie'::TEXT AS type, id, title, original_title, info, poster_url, external_source, external_id, created_by, created_at FROM anime_movies
UNION ALL
SELECT 'cartoon_series'::TEXT AS type, id, title, original_title, info, poster_url, external_source, external_id, created_by, created_at FROM cartoon_series
UNION ALL
SELECT 'cartoon_movie'::TEXT AS type, id, title, original_title, info, poster_url, external_source, external_id, created_by, created_at FROM cartoon_movies
UNION ALL
SELECT 'game'::TEXT AS type, id, title, original_title, info, poster_url, external_source, external_id, created_by, created_at FROM games;

DROP TABLE media_objects;

ANALYZE manga, manhwa, manhua, light_novels, comics, books, series, movies, doramas,
    anime_series, anime_movies, cartoon_series, cartoon_movies, games,
    reviews, list_template_items, list_template_version_items;

-- +goose Down
-- Merging back needs ids and external keys unique across all type tables; otherwise refuse.
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM catalog_items GROUP BY id HAVING count(*) > 1) THEN
        RAISE EXCEPTION 'catalog rollback: duplicate % across type tables', 'id';
    END IF;
    IF EXISTS (
        SELECT 1 FROM catalog_items WHERE external_source IS NOT NULL
        GROUP BY external_source, external_id HAVING count(*) > 1
    ) THEN
        RAISE EXCEPTION 'catalog rollback: duplicate % across type tables', '(external_source, external_id)';
    END IF;
END $$;
-- +goose StatementEnd

CREATE TABLE media_objects (
    id UUID NOT NULL,
    title TEXT NOT NULL,
    type TEXT NOT NULL,
    poster_url TEXT NULL,
    external_source TEXT NULL,
    external_id TEXT NULL,
    created_by UUID NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    original_title TEXT NULL,
    info JSON NOT NULL,
    CONSTRAINT media_objects_pkey PRIMARY KEY (id),
    CONSTRAINT media_objects_type_fkey FOREIGN KEY (type) REFERENCES review_types (code),
    CONSTRAINT media_objects_created_by_fkey FOREIGN KEY (created_by) REFERENCES users (id),
    CONSTRAINT media_objects_title_chk CHECK (char_length(title) BETWEEN 1 AND 200),
    CONSTRAINT media_objects_external_pair_chk CHECK (
        (external_source IS NULL AND external_id IS NULL)
        OR (external_source IS NOT NULL AND external_id IS NOT NULL)
    ),
    CONSTRAINT media_objects_poster_chk CHECK (
        poster_url IS NULL OR (char_length(poster_url) BETWEEN 8 AND 2048 AND poster_url LIKE 'https://%')
    ),
    CONSTRAINT media_objects_original_title_chk CHECK (
        original_title IS NULL OR char_length(original_title) BETWEEN 1 AND 200
    ),
    CONSTRAINT media_objects_info_chk CHECK (
        (json_typeof(info) = 'object'
        AND json_typeof(info->'releaseStatus') = 'string'
        AND info->>'releaseStatus' IN ('announced', 'ongoing', 'completed', 'hiatus')
        AND (info->'genre' IS NULL OR json_typeof(info->'genre') = 'null'
            OR (json_typeof(info->'genre') = 'string' AND char_length(info->>'genre') BETWEEN 1 AND 100))
        AND (info->'releaseYear' IS NULL OR json_typeof(info->'releaseYear') = 'null'
            OR (json_typeof(info->'releaseYear') = 'number'
                AND info->>'releaseYear' ~ '^[0-9]{4}$'
                AND (info->>'releaseYear')::numeric BETWEEN 1800 AND 2100))) IS TRUE
    )
);
CREATE INDEX media_objects_created_at_idx ON media_objects (created_at DESC);
CREATE UNIQUE INDEX media_objects_external_uidx ON media_objects (external_source, external_id)
    WHERE external_source IS NOT NULL;
CREATE INDEX media_objects_type_idx ON media_objects (type);

-- Read from the tables, not the view: the view has no updated_at.
INSERT INTO media_objects (id, type, title, original_title, info, poster_url, external_source, external_id, created_by, created_at, updated_at)
SELECT id, 'manga', title, original_title, info, poster_url, external_source, external_id, created_by, created_at, updated_at FROM manga
UNION ALL
SELECT id, 'manhwa', title, original_title, info, poster_url, external_source, external_id, created_by, created_at, updated_at FROM manhwa
UNION ALL
SELECT id, 'manhua', title, original_title, info, poster_url, external_source, external_id, created_by, created_at, updated_at FROM manhua
UNION ALL
SELECT id, 'light_novel', title, original_title, info, poster_url, external_source, external_id, created_by, created_at, updated_at FROM light_novels
UNION ALL
SELECT id, 'comic', title, original_title, info, poster_url, external_source, external_id, created_by, created_at, updated_at FROM comics
UNION ALL
SELECT id, 'book', title, original_title, info, poster_url, external_source, external_id, created_by, created_at, updated_at FROM books
UNION ALL
SELECT id, 'series', title, original_title, info, poster_url, external_source, external_id, created_by, created_at, updated_at FROM series
UNION ALL
SELECT id, 'movie', title, original_title, info, poster_url, external_source, external_id, created_by, created_at, updated_at FROM movies
UNION ALL
SELECT id, 'dorama', title, original_title, info, poster_url, external_source, external_id, created_by, created_at, updated_at FROM doramas
UNION ALL
SELECT id, 'anime_series', title, original_title, info, poster_url, external_source, external_id, created_by, created_at, updated_at FROM anime_series
UNION ALL
SELECT id, 'anime_movie', title, original_title, info, poster_url, external_source, external_id, created_by, created_at, updated_at FROM anime_movies
UNION ALL
SELECT id, 'cartoon_series', title, original_title, info, poster_url, external_source, external_id, created_by, created_at, updated_at FROM cartoon_series
UNION ALL
SELECT id, 'cartoon_movie', title, original_title, info, poster_url, external_source, external_id, created_by, created_at, updated_at FROM cartoon_movies
UNION ALL
SELECT id, 'game', title, original_title, info, poster_url, external_source, external_id, created_by, created_at, updated_at FROM games;

DROP TRIGGER reviews_reviewable_check ON reviews;
DROP TRIGGER list_template_items_reviewable_check ON list_template_items;
DROP TRIGGER list_template_version_items_reviewable_check ON list_template_version_items;

ALTER TABLE reviews ADD COLUMN media_object_id UUID NULL;
UPDATE reviews SET media_object_id = reviewable_id;
ALTER TABLE reviews
    ALTER COLUMN media_object_id SET NOT NULL,
    ADD CONSTRAINT reviews_media_object_id_fkey FOREIGN KEY (media_object_id) REFERENCES media_objects (id),
    DROP COLUMN reviewable_type,
    DROP COLUMN reviewable_id;
CREATE UNIQUE INDEX reviews_author_media_uidx ON reviews (author_id, media_object_id);
CREATE INDEX reviews_media_created_idx ON reviews (media_object_id, created_at DESC);
CREATE INDEX reviews_media_likes_idx
    ON reviews (media_object_id, likes_count DESC, created_at DESC, id DESC)
    WHERE status = 'published';

ALTER TABLE list_template_items ADD COLUMN media_object_id UUID NULL;
UPDATE list_template_items SET media_object_id = reviewable_id WHERE reviewable_id IS NOT NULL;
ALTER TABLE list_template_items
    ADD CONSTRAINT list_template_items_media_object_id_fkey FOREIGN KEY (media_object_id)
        REFERENCES media_objects (id) ON DELETE SET NULL,
    DROP COLUMN reviewable_type,
    DROP COLUMN reviewable_id;

ALTER TABLE list_template_version_items ADD COLUMN media_object_id UUID NULL;
UPDATE list_template_version_items SET media_object_id = reviewable_id WHERE reviewable_id IS NOT NULL;
ALTER TABLE list_template_version_items
    ADD CONSTRAINT list_template_version_items_media_object_id_fkey FOREIGN KEY (media_object_id)
        REFERENCES media_objects (id) ON DELETE SET NULL,
    DROP COLUMN reviewable_type,
    DROP COLUMN reviewable_id;

CREATE UNIQUE INDEX list_template_items_work_uidx ON list_template_items (template_id, media_object_id)
    WHERE media_object_id IS NOT NULL;

DROP VIEW catalog_items;
DROP TABLE manga;
DROP TABLE manhwa;
DROP TABLE manhua;
DROP TABLE light_novels;
DROP TABLE comics;
DROP TABLE books;
DROP TABLE series;
DROP TABLE movies;
DROP TABLE doramas;
DROP TABLE anime_series;
DROP TABLE anime_movies;
DROP TABLE cartoon_series;
DROP TABLE cartoon_movies;
DROP TABLE games;
DROP FUNCTION catalog_item_id_immutable();
DROP FUNCTION catalog_item_unlink_lists();
DROP FUNCTION catalog_item_restrict_reviews();
DROP FUNCTION catalog_reviewable_check();
DROP FUNCTION catalog_item_lock(TEXT, UUID);
