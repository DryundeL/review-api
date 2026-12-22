-- +goose Up
-- Review blocks are gone, so their achievements cannot be earned: hide them, keep unlocks and points.
UPDATE achievements SET is_active = FALSE, updated_at = NOW()
WHERE code IN ('wordsmith_10', 'wordsmith_50', 'wordsmith_100');

INSERT INTO achievements (id, code, title, description, metric, target, reward_points, sort_order) VALUES
    ('a0000001-0001-4000-8000-000000000020', 'top_1', 'First top', 'Publish your first top', 'tops_published', 1, 5, 320),
    ('a0000001-0001-4000-8000-000000000021', 'top_3', 'Warming up', 'Publish 3 tops', 'tops_published', 3, 10, 330),
    ('a0000001-0001-4000-8000-000000000022', 'top_5', 'Curator', 'Publish 5 tops', 'tops_published', 5, 15, 340),
    ('a0000001-0001-4000-8000-000000000023', 'top_10', 'List lover', 'Publish 10 tops', 'tops_published', 10, 20, 350),
    ('a0000001-0001-4000-8000-000000000024', 'top_20', 'Top master', 'Publish 20 tops', 'tops_published', 20, 25, 360),
    ('a0000001-0001-4000-8000-000000000025', 'top_50', 'Top legend', 'Publish 50 tops', 'tops_published', 50, 50, 370),
    ('a0000001-0001-4000-8000-000000000026', 'top_100', 'Hall of fame', 'Publish 100 tops', 'tops_published', 100, 75, 380),
    ('a0000001-0001-4000-8000-000000000027', 'top_format_tiers', 'Tier maker', 'Publish a tier list', 'tops_format_tiers', 1, 5, 390),
    ('a0000001-0001-4000-8000-000000000028', 'top_format_ranked', 'Ranker', 'Publish a ranked top', 'tops_format_ranked', 1, 5, 400),
    ('a0000001-0001-4000-8000-000000000029', 'top_format_collection', 'Collector', 'Publish a collection', 'tops_format_collection', 1, 5, 410),
    ('a0000001-0001-4000-8000-00000000002a', 'top_liked_10', 'Tastemaker', 'Receive 10 likes on your tops', 'top_likes_received', 10, 5, 420),
    ('a0000001-0001-4000-8000-00000000002b', 'top_liked_25', 'Good taste', 'Receive 25 likes on your tops', 'top_likes_received', 25, 10, 430),
    ('a0000001-0001-4000-8000-00000000002c', 'top_liked_50', 'Trendsetter', 'Receive 50 likes on your tops', 'top_likes_received', 50, 15, 440),
    ('a0000001-0001-4000-8000-00000000002d', 'top_liked_100', 'Top star', 'Receive 100 likes on your tops', 'top_likes_received', 100, 25, 450),
    ('a0000001-0001-4000-8000-00000000002e', 'top_liked_250', 'Living legend', 'Receive 250 likes on your tops', 'top_likes_received', 250, 50, 460),
    ('a0000001-0001-4000-8000-00000000002f', 'top_fan_10', 'Top fan', 'Like 10 tops', 'top_likes_given', 10, 5, 470),
    ('a0000001-0001-4000-8000-000000000030', 'top_fan_50', 'Connoisseur', 'Like 50 tops', 'top_likes_given', 50, 15, 480),
    ('a0000001-0001-4000-8000-000000000031', 'top_fan_100', 'Top judge', 'Like 100 tops', 'top_likes_given', 100, 25, 490);

-- Credit existing public tops and likes. Source keys match the gamification consumers of
-- list_result.published and list_result.voted, so later events cannot count anything twice.
-- Events recorded already (by a worker running after a rollback) are in the metrics, so only
-- the inserted ones are added.
WITH tops AS (
    SELECT r.id, r.author_id, v.format
    FROM list_results r
    JOIN list_templates t ON t.id = r.template_id
    JOIN list_template_versions v ON v.id = r.version_id
    WHERE r.status = 'published' AND r.visibility = 'public' AND r.deleted_at IS NULL
        AND r.moderation_hidden_at IS NULL AND t.moderation_hidden_at IS NULL
), likes AS (
    SELECT o.id, o.author_id, l.user_id
    FROM tops o
    JOIN list_result_votes l ON l.result_id = o.id
    WHERE l.is_like AND l.user_id <> o.author_id
), credited AS (
    INSERT INTO achievement_metric_events (source_key, user_id, metric, delta)
    SELECT 'ach:top:' || id || ':published', author_id, 'tops_published', 1 FROM tops
    UNION ALL
    SELECT 'ach:top:' || id || ':format', author_id, 'tops_format_' || format, 1 FROM tops
    UNION ALL
    SELECT 'ach:top_like_given:' || id || ':' || user_id, user_id, 'top_likes_given', 1 FROM likes
    UNION ALL
    SELECT 'ach:top_like_recv:' || id || ':' || user_id, author_id, 'top_likes_received', 1 FROM likes
    ON CONFLICT (source_key) DO NOTHING
    RETURNING user_id, metric
)
INSERT INTO user_achievement_metrics AS m (user_id, metric, value)
SELECT user_id, metric, COUNT(*) FROM credited GROUP BY user_id, metric
ON CONFLICT (user_id, metric) DO UPDATE
SET value = m.value + EXCLUDED.value, updated_at = NOW();

INSERT INTO user_achievements (user_id, achievement_id)
SELECT m.user_id, a.id
FROM user_achievement_metrics m
JOIN achievements a ON a.metric = m.metric AND a.target <= m.value
WHERE m.metric IN ('tops_published', 'tops_format_tiers', 'tops_format_ranked', 'tops_format_collection',
    'top_likes_received', 'top_likes_given');

-- Only grants inserted here reach the balance: after a rollback the old ones are already paid.
WITH granted AS (
    INSERT INTO point_grants (id, user_id, amount, reason, source_key)
    SELECT gen_random_uuid(), ua.user_id, a.reward_points, 'achievement', 'achievement:' || a.id || ':' || ua.user_id
    FROM user_achievements ua
    JOIN achievements a ON a.id = ua.achievement_id
    WHERE a.reward_points > 0 AND a.metric IN ('tops_published', 'tops_format_tiers', 'tops_format_ranked', 'tops_format_collection',
    'top_likes_received', 'top_likes_given')
    ON CONFLICT (source_key) DO NOTHING
    RETURNING user_id, amount
)
INSERT INTO gamification_profiles AS p (user_id, points_balance)
SELECT user_id, SUM(amount) FROM granted GROUP BY user_id
ON CONFLICT (user_id) DO UPDATE
SET points_balance = p.points_balance + EXCLUDED.points_balance, updated_at = NOW();

-- +goose Down
-- Granted points and their point_grants stay: the points may be spent already.
DELETE FROM user_achievements
WHERE achievement_id IN (SELECT id FROM achievements WHERE metric IN ('tops_published', 'tops_format_tiers', 'tops_format_ranked', 'tops_format_collection',
    'top_likes_received', 'top_likes_given'));
DELETE FROM user_achievement_metrics WHERE metric IN ('tops_published', 'tops_format_tiers', 'tops_format_ranked', 'tops_format_collection',
    'top_likes_received', 'top_likes_given');
DELETE FROM achievement_metric_events WHERE metric IN ('tops_published', 'tops_format_tiers', 'tops_format_ranked', 'tops_format_collection',
    'top_likes_received', 'top_likes_given');
DELETE FROM achievements WHERE metric IN ('tops_published', 'tops_format_tiers', 'tops_format_ranked', 'tops_format_collection',
    'top_likes_received', 'top_likes_given');
UPDATE achievements SET is_active = TRUE, updated_at = NOW()
WHERE code IN ('wordsmith_10', 'wordsmith_50', 'wordsmith_100');
