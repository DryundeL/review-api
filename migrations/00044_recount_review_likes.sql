-- +goose Up
-- Before the vote handler locked the review, concurrent likes of one user each bumped likes_count
-- while review_votes kept a single row. Recount the counter from the votes; only drifted rows are
-- written.
UPDATE reviews r
SET likes_count = c.likes
FROM (
    SELECT r2.id, COUNT(v.review_id) FILTER (WHERE v.is_like)::integer AS likes
    FROM reviews r2
    LEFT JOIN review_votes v ON v.review_id = r2.id
    GROUP BY r2.id
) c
WHERE c.id = r.id AND r.likes_count <> c.likes;

-- +goose Down
-- Data fix only: the drifted values are not kept, there is nothing to restore.
SELECT 1;
