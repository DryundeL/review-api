-- +goose Up
-- Richer catalog metadata. Genres and countries become array columns so they can be
-- filtered; type-specific details (authors, platforms, links, ...) stay in info, now JSONB.
-- The domain validates details per type; the database keeps what every row must hold.
-- The single info.genre moves into genres. Changing info's type rewrites each table under
-- an exclusive lock; the catalog is small enough for that.

DROP VIEW catalog_items;

-- +goose StatementBegin
CREATE FUNCTION catalog_genres_valid(value TEXT[]) RETURNS BOOLEAN
LANGUAGE sql IMMUTABLE STRICT PARALLEL SAFE AS $$
    SELECT COALESCE(array_ndims(value), 1) = 1
        AND cardinality(value) <= 10
        AND NOT EXISTS (SELECT 1 FROM unnest(value) AS g WHERE g IS NULL OR char_length(g) NOT BETWEEN 1 AND 100)
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION catalog_countries_valid(value TEXT[]) RETURNS BOOLEAN
LANGUAGE sql IMMUTABLE STRICT PARALLEL SAFE AS $$
    SELECT COALESCE(array_ndims(value), 1) = 1
        AND cardinality(value) <= 10
        AND NOT EXISTS (SELECT 1 FROM unnest(value) AS c WHERE c IS NULL OR c !~ '^[A-Z]{2}$')
$$;
-- +goose StatementEnd

-- +goose StatementBegin
DO $$
DECLARE
    t TEXT;
BEGIN
    FOREACH t IN ARRAY ARRAY['manga', 'manhwa', 'manhua', 'light_novels', 'comics', 'books', 'series',
        'movies', 'doramas', 'anime_series', 'anime_movies', 'cartoon_series', 'cartoon_movies', 'games']
    LOOP
        EXECUTE format('ALTER TABLE %I DROP CONSTRAINT %I', t, t || '_info_chk');
        EXECUTE format('ALTER TABLE %I ALTER COLUMN info TYPE JSONB USING info::jsonb', t);
        EXECUTE format($sql$
            ALTER TABLE %I
                ADD COLUMN genres TEXT[] NOT NULL DEFAULT '{}',
                ADD COLUMN countries TEXT[] NOT NULL DEFAULT '{}'
        $sql$, t);
        EXECUTE format($sql$
            UPDATE %I SET
                genres = CASE WHEN jsonb_typeof(info->'genre') = 'string' THEN ARRAY[info->>'genre'] ELSE '{}' END,
                info = info - 'genre'
            WHERE info ? 'genre'
        $sql$, t);
        EXECUTE format($sql$
            ALTER TABLE %I
                ADD CONSTRAINT %I CHECK (
                    (jsonb_typeof(info) = 'object'
                    AND octet_length(info::text) <= 65536
                    AND NOT (info ? 'genre')
                    AND jsonb_typeof(info->'releaseStatus') = 'string'
                    AND info->>'releaseStatus' IN ('announced', 'ongoing', 'completed', 'hiatus')
                    AND (info->'releaseYear' IS NULL OR jsonb_typeof(info->'releaseYear') = 'null'
                        OR (jsonb_typeof(info->'releaseYear') = 'number'
                            AND info->>'releaseYear' ~ '^[0-9]{4}$'
                            AND (info->>'releaseYear')::numeric BETWEEN 1800 AND 2100))) IS TRUE
                ),
                ADD CONSTRAINT %I CHECK (catalog_genres_valid(genres)),
                ADD CONSTRAINT %I CHECK (catalog_countries_valid(countries))
        $sql$, t, t || '_info_chk', t || '_genres_chk', t || '_countries_chk');
    END LOOP;
END $$;
-- +goose StatementEnd

CREATE VIEW catalog_items AS
SELECT 'manga'::TEXT AS type, id, title, original_title, info, poster_url, external_source, external_id, created_by, created_at, genres, countries FROM manga
UNION ALL
SELECT 'manhwa'::TEXT AS type, id, title, original_title, info, poster_url, external_source, external_id, created_by, created_at, genres, countries FROM manhwa
UNION ALL
SELECT 'manhua'::TEXT AS type, id, title, original_title, info, poster_url, external_source, external_id, created_by, created_at, genres, countries FROM manhua
UNION ALL
SELECT 'light_novel'::TEXT AS type, id, title, original_title, info, poster_url, external_source, external_id, created_by, created_at, genres, countries FROM light_novels
UNION ALL
SELECT 'comic'::TEXT AS type, id, title, original_title, info, poster_url, external_source, external_id, created_by, created_at, genres, countries FROM comics
UNION ALL
SELECT 'book'::TEXT AS type, id, title, original_title, info, poster_url, external_source, external_id, created_by, created_at, genres, countries FROM books
UNION ALL
SELECT 'series'::TEXT AS type, id, title, original_title, info, poster_url, external_source, external_id, created_by, created_at, genres, countries FROM series
UNION ALL
SELECT 'movie'::TEXT AS type, id, title, original_title, info, poster_url, external_source, external_id, created_by, created_at, genres, countries FROM movies
UNION ALL
SELECT 'dorama'::TEXT AS type, id, title, original_title, info, poster_url, external_source, external_id, created_by, created_at, genres, countries FROM doramas
UNION ALL
SELECT 'anime_series'::TEXT AS type, id, title, original_title, info, poster_url, external_source, external_id, created_by, created_at, genres, countries FROM anime_series
UNION ALL
SELECT 'anime_movie'::TEXT AS type, id, title, original_title, info, poster_url, external_source, external_id, created_by, created_at, genres, countries FROM anime_movies
UNION ALL
SELECT 'cartoon_series'::TEXT AS type, id, title, original_title, info, poster_url, external_source, external_id, created_by, created_at, genres, countries FROM cartoon_series
UNION ALL
SELECT 'cartoon_movie'::TEXT AS type, id, title, original_title, info, poster_url, external_source, external_id, created_by, created_at, genres, countries FROM cartoon_movies
UNION ALL
SELECT 'game'::TEXT AS type, id, title, original_title, info, poster_url, external_source, external_id, created_by, created_at, genres, countries FROM games;

-- +goose Down
-- The first genre goes back to info.genre; the other genres and the countries are lost.
-- Details stay in info: the previous schema ignores keys it does not know.
DROP VIEW catalog_items;

-- +goose StatementBegin
DO $$
DECLARE
    t TEXT;
BEGIN
    FOREACH t IN ARRAY ARRAY['manga', 'manhwa', 'manhua', 'light_novels', 'comics', 'books', 'series',
        'movies', 'doramas', 'anime_series', 'anime_movies', 'cartoon_series', 'cartoon_movies', 'games']
    LOOP
        EXECUTE format('ALTER TABLE %I DROP CONSTRAINT %I, DROP CONSTRAINT %I, DROP CONSTRAINT %I',
            t, t || '_info_chk', t || '_genres_chk', t || '_countries_chk');
        EXECUTE format($sql$
            UPDATE %I SET info = info || jsonb_build_object('genre', genres[1])
            WHERE cardinality(genres) > 0
        $sql$, t);
        EXECUTE format('ALTER TABLE %I DROP COLUMN genres, DROP COLUMN countries', t);
        EXECUTE format('ALTER TABLE %I ALTER COLUMN info TYPE JSON USING info::json', t);
        EXECUTE format($sql$
            ALTER TABLE %I ADD CONSTRAINT %I CHECK (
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
        $sql$, t, t || '_info_chk');
    END LOOP;
END $$;
-- +goose StatementEnd

DROP FUNCTION catalog_countries_valid(TEXT[]);
DROP FUNCTION catalog_genres_valid(TEXT[]);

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
