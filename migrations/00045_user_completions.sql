-- +goose Up
-- Works a user has completed (read / watched / played). Owned by the library module.
-- A work is referenced by (type, id) like reviews: the existing check trigger keeps the reference
-- valid, and deleting a work drops its completions instead of blocking the delete.
CREATE TABLE user_completions (
    user_id UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    reviewable_type TEXT NOT NULL,
    reviewable_id UUID NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (user_id, reviewable_type, reviewable_id)
);
CREATE INDEX user_completions_user_created_idx ON user_completions (user_id, created_at DESC, reviewable_id DESC);
CREATE INDEX user_completions_reviewable_idx ON user_completions (reviewable_type, reviewable_id);

CREATE TRIGGER user_completions_reviewable_check BEFORE INSERT OR UPDATE OF reviewable_type, reviewable_id ON user_completions
    FOR EACH ROW EXECUTE FUNCTION catalog_reviewable_check();

-- TG_ARGV[0] is the type code of the catalog table.
-- +goose StatementBegin
CREATE FUNCTION catalog_item_drop_completions() RETURNS TRIGGER
LANGUAGE plpgsql AS $$
BEGIN
    DELETE FROM user_completions WHERE reviewable_type = TG_ARGV[0] AND reviewable_id = OLD.id;
    RETURN NULL;
END $$;
-- +goose StatementEnd

CREATE TRIGGER manga_drop_completions AFTER DELETE ON manga
    FOR EACH ROW EXECUTE FUNCTION catalog_item_drop_completions('manga');
CREATE TRIGGER manhwa_drop_completions AFTER DELETE ON manhwa
    FOR EACH ROW EXECUTE FUNCTION catalog_item_drop_completions('manhwa');
CREATE TRIGGER manhua_drop_completions AFTER DELETE ON manhua
    FOR EACH ROW EXECUTE FUNCTION catalog_item_drop_completions('manhua');
CREATE TRIGGER light_novels_drop_completions AFTER DELETE ON light_novels
    FOR EACH ROW EXECUTE FUNCTION catalog_item_drop_completions('light_novel');
CREATE TRIGGER comics_drop_completions AFTER DELETE ON comics
    FOR EACH ROW EXECUTE FUNCTION catalog_item_drop_completions('comic');
CREATE TRIGGER books_drop_completions AFTER DELETE ON books
    FOR EACH ROW EXECUTE FUNCTION catalog_item_drop_completions('book');
CREATE TRIGGER series_drop_completions AFTER DELETE ON series
    FOR EACH ROW EXECUTE FUNCTION catalog_item_drop_completions('series');
CREATE TRIGGER movies_drop_completions AFTER DELETE ON movies
    FOR EACH ROW EXECUTE FUNCTION catalog_item_drop_completions('movie');
CREATE TRIGGER doramas_drop_completions AFTER DELETE ON doramas
    FOR EACH ROW EXECUTE FUNCTION catalog_item_drop_completions('dorama');
CREATE TRIGGER anime_series_drop_completions AFTER DELETE ON anime_series
    FOR EACH ROW EXECUTE FUNCTION catalog_item_drop_completions('anime_series');
CREATE TRIGGER anime_movies_drop_completions AFTER DELETE ON anime_movies
    FOR EACH ROW EXECUTE FUNCTION catalog_item_drop_completions('anime_movie');
CREATE TRIGGER cartoon_series_drop_completions AFTER DELETE ON cartoon_series
    FOR EACH ROW EXECUTE FUNCTION catalog_item_drop_completions('cartoon_series');
CREATE TRIGGER cartoon_movies_drop_completions AFTER DELETE ON cartoon_movies
    FOR EACH ROW EXECUTE FUNCTION catalog_item_drop_completions('cartoon_movie');
CREATE TRIGGER games_drop_completions AFTER DELETE ON games
    FOR EACH ROW EXECUTE FUNCTION catalog_item_drop_completions('game');

-- A published review means the author completed the work.
INSERT INTO user_completions (user_id, reviewable_type, reviewable_id, created_at)
SELECT author_id, reviewable_type, reviewable_id, COALESCE(published_at, created_at) FROM reviews WHERE status = 'published'
ON CONFLICT DO NOTHING;

-- +goose Down
DROP TRIGGER IF EXISTS manga_drop_completions ON manga;
DROP TRIGGER IF EXISTS manhwa_drop_completions ON manhwa;
DROP TRIGGER IF EXISTS manhua_drop_completions ON manhua;
DROP TRIGGER IF EXISTS light_novels_drop_completions ON light_novels;
DROP TRIGGER IF EXISTS comics_drop_completions ON comics;
DROP TRIGGER IF EXISTS books_drop_completions ON books;
DROP TRIGGER IF EXISTS series_drop_completions ON series;
DROP TRIGGER IF EXISTS movies_drop_completions ON movies;
DROP TRIGGER IF EXISTS doramas_drop_completions ON doramas;
DROP TRIGGER IF EXISTS anime_series_drop_completions ON anime_series;
DROP TRIGGER IF EXISTS anime_movies_drop_completions ON anime_movies;
DROP TRIGGER IF EXISTS cartoon_series_drop_completions ON cartoon_series;
DROP TRIGGER IF EXISTS cartoon_movies_drop_completions ON cartoon_movies;
DROP TRIGGER IF EXISTS games_drop_completions ON games;
DROP FUNCTION IF EXISTS catalog_item_drop_completions();
DROP TABLE IF EXISTS user_completions;
