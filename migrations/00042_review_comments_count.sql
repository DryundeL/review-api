-- +goose Up
-- Denormalized number of comments of a review (replies included), as likes_count in 00009.
-- Kept in step by the comment writer in the same transaction as the INSERT.
ALTER TABLE reviews
    ADD COLUMN comments_count INTEGER NOT NULL DEFAULT 0,
    ADD CONSTRAINT reviews_comments_count_chk CHECK (comments_count >= 0);

UPDATE reviews r
SET comments_count = c.cnt
FROM (
    SELECT review_id, COUNT(*)::integer AS cnt
    FROM review_comments
    GROUP BY review_id
) c
WHERE c.review_id = r.id;

-- +goose Down
ALTER TABLE reviews DROP COLUMN IF EXISTS comments_count;
