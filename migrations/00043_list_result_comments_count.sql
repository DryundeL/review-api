-- +goose Up
-- Denormalized number of comments of a list result (replies included), as reviews.comments_count
-- in 00042. Kept in step by the comment writer in the same transaction as the INSERT.
ALTER TABLE list_results
    ADD COLUMN comments_count INTEGER NOT NULL DEFAULT 0,
    ADD CONSTRAINT list_results_comments_count_chk CHECK (comments_count >= 0);

UPDATE list_results r
SET comments_count = c.cnt
FROM (
    SELECT result_id, COUNT(*)::integer AS cnt
    FROM list_result_comments
    GROUP BY result_id
) c
WHERE c.result_id = r.id;

-- +goose Down
ALTER TABLE list_results DROP COLUMN IF EXISTS comments_count;
