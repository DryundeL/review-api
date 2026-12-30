-- +goose Up
-- Titles added by people can be removed by the owner. An option of a battle keeps its name and
-- picture, as an item of a tier list does, and only loses the link.
-- TG_ARGV[0] is the type code of the catalog table.
-- +goose StatementBegin
CREATE FUNCTION catalog_item_unlink_battles() RETURNS TRIGGER
LANGUAGE plpgsql AS $$
BEGIN
    UPDATE battle_options SET media_object_type = NULL, media_object_id = NULL
    WHERE media_object_type = TG_ARGV[0] AND media_object_id = OLD.id;
    RETURN NULL;
END $$;
-- +goose StatementEnd

CREATE TRIGGER manga_unlink_battles AFTER DELETE ON manga
    FOR EACH ROW EXECUTE FUNCTION catalog_item_unlink_battles('manga');
CREATE TRIGGER manhwa_unlink_battles AFTER DELETE ON manhwa
    FOR EACH ROW EXECUTE FUNCTION catalog_item_unlink_battles('manhwa');
CREATE TRIGGER manhua_unlink_battles AFTER DELETE ON manhua
    FOR EACH ROW EXECUTE FUNCTION catalog_item_unlink_battles('manhua');
CREATE TRIGGER light_novels_unlink_battles AFTER DELETE ON light_novels
    FOR EACH ROW EXECUTE FUNCTION catalog_item_unlink_battles('light_novel');
CREATE TRIGGER comics_unlink_battles AFTER DELETE ON comics
    FOR EACH ROW EXECUTE FUNCTION catalog_item_unlink_battles('comic');
CREATE TRIGGER books_unlink_battles AFTER DELETE ON books
    FOR EACH ROW EXECUTE FUNCTION catalog_item_unlink_battles('book');
CREATE TRIGGER series_unlink_battles AFTER DELETE ON series
    FOR EACH ROW EXECUTE FUNCTION catalog_item_unlink_battles('series');
CREATE TRIGGER movies_unlink_battles AFTER DELETE ON movies
    FOR EACH ROW EXECUTE FUNCTION catalog_item_unlink_battles('movie');
CREATE TRIGGER doramas_unlink_battles AFTER DELETE ON doramas
    FOR EACH ROW EXECUTE FUNCTION catalog_item_unlink_battles('dorama');
CREATE TRIGGER anime_series_unlink_battles AFTER DELETE ON anime_series
    FOR EACH ROW EXECUTE FUNCTION catalog_item_unlink_battles('anime_series');
CREATE TRIGGER anime_movies_unlink_battles AFTER DELETE ON anime_movies
    FOR EACH ROW EXECUTE FUNCTION catalog_item_unlink_battles('anime_movie');
CREATE TRIGGER cartoon_series_unlink_battles AFTER DELETE ON cartoon_series
    FOR EACH ROW EXECUTE FUNCTION catalog_item_unlink_battles('cartoon_series');
CREATE TRIGGER cartoon_movies_unlink_battles AFTER DELETE ON cartoon_movies
    FOR EACH ROW EXECUTE FUNCTION catalog_item_unlink_battles('cartoon_movie');
CREATE TRIGGER games_unlink_battles AFTER DELETE ON games
    FOR EACH ROW EXECUTE FUNCTION catalog_item_unlink_battles('game');

-- +goose Down
DROP TRIGGER IF EXISTS manga_unlink_battles ON manga;
DROP TRIGGER IF EXISTS manhwa_unlink_battles ON manhwa;
DROP TRIGGER IF EXISTS manhua_unlink_battles ON manhua;
DROP TRIGGER IF EXISTS light_novels_unlink_battles ON light_novels;
DROP TRIGGER IF EXISTS comics_unlink_battles ON comics;
DROP TRIGGER IF EXISTS books_unlink_battles ON books;
DROP TRIGGER IF EXISTS series_unlink_battles ON series;
DROP TRIGGER IF EXISTS movies_unlink_battles ON movies;
DROP TRIGGER IF EXISTS doramas_unlink_battles ON doramas;
DROP TRIGGER IF EXISTS anime_series_unlink_battles ON anime_series;
DROP TRIGGER IF EXISTS anime_movies_unlink_battles ON anime_movies;
DROP TRIGGER IF EXISTS cartoon_series_unlink_battles ON cartoon_series;
DROP TRIGGER IF EXISTS cartoon_movies_unlink_battles ON cartoon_movies;
DROP TRIGGER IF EXISTS games_unlink_battles ON games;
DROP FUNCTION IF EXISTS catalog_item_unlink_battles();
