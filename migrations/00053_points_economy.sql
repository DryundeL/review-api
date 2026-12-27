-- +goose Up
-- Points are earned slower now, and everything in the shop costs three times more.
UPDATE shop_items SET price = LEAST(price::bigint * 3, 2147483647)::int, updated_at = NOW();

-- The daily limit of paid reviews counts recent grants of one user.
CREATE INDEX point_grants_user_reason_idx ON point_grants (user_id, reason, created_at);

-- Reward items are granted for unlocking every active achievement and have no price.
ALTER TABLE shop_items
    ADD COLUMN reward_only BOOLEAN NOT NULL DEFAULT FALSE,
    DROP CONSTRAINT shop_items_price_chk,
    ADD CONSTRAINT shop_items_price_chk CHECK (CASE WHEN reward_only THEN price = 0 ELSE price > 0 END);

INSERT INTO shop_items (id, code, kind, title, price, sort_order, reward_only) VALUES
    ('b0000001-0001-4000-8000-000000000001', 'complete_frame', 'avatar_frame', 'Completionist frame', 0, 10000, TRUE),
    ('b0000001-0001-4000-8000-000000000002', 'complete_background', 'background', 'Completionist background', 0, 10000, TRUE),
    ('b0000001-0001-4000-8000-000000000003', 'complete_backdrop', 'backdrop', 'Completionist backdrop', 0, 10000, TRUE);

INSERT INTO achievements (id, code, title, description, metric, target, reward_points, sort_order) VALUES
    ('a0000001-0001-4000-8000-000000000032', 'battle_1', 'First battle', 'Create your first battle', 'battles_published', 1, 5, 500),
    ('a0000001-0001-4000-8000-000000000033', 'battle_5', 'Instigator', 'Create 5 battles', 'battles_published', 5, 10, 510),
    ('a0000001-0001-4000-8000-000000000034', 'battle_10', 'Arena host', 'Create 10 battles', 'battles_published', 10, 15, 520),
    ('a0000001-0001-4000-8000-000000000035', 'battle_25', 'Warlord', 'Create 25 battles', 'battles_published', 25, 25, 530),
    ('a0000001-0001-4000-8000-000000000036', 'battle_voter_10', 'Voter', 'Vote in 10 battles of others', 'battle_votes_given', 10, 5, 540),
    ('a0000001-0001-4000-8000-000000000037', 'battle_voter_50', 'Referee', 'Vote in 50 battles of others', 'battle_votes_given', 50, 15, 550),
    ('a0000001-0001-4000-8000-000000000038', 'battle_voter_100', 'Supreme judge', 'Vote in 100 battles of others', 'battle_votes_given', 100, 25, 560),
    ('a0000001-0001-4000-8000-000000000039', 'battle_crowd_10', 'Conversation starter', 'Collect 10 votes in your battles', 'battle_votes_received', 10, 5, 570),
    ('a0000001-0001-4000-8000-00000000003a', 'battle_crowd_50', 'Crowd puller', 'Collect 50 votes in your battles', 'battle_votes_received', 50, 15, 580),
    ('a0000001-0001-4000-8000-00000000003b', 'battle_crowd_100', 'Full house', 'Collect 100 votes in your battles', 'battle_votes_received', 100, 25, 590),
    ('a0000001-0001-4000-8000-00000000003c', 'battle_crowd_250', 'Colosseum', 'Collect 250 votes in your battles', 'battle_votes_received', 250, 50, 600);

-- Credit existing battles and votes, as migration 00051 did for tops. Source keys match the
-- gamification consumers of battle.published and battle.voted, so later events cannot count
-- anything twice, and only the events inserted here are added to the metrics.
WITH open_battles AS (
    SELECT id, author_id FROM battles WHERE deleted_at IS NULL AND moderation_hidden_at IS NULL
), votes AS (
    SELECT b.id, b.author_id, v.user_id
    FROM open_battles b
    JOIN battle_votes v ON v.battle_id = b.id
    WHERE v.user_id <> b.author_id
), credited AS (
    INSERT INTO achievement_metric_events (source_key, user_id, metric, delta)
    SELECT 'ach:battle:' || id || ':published', author_id, 'battles_published', 1 FROM open_battles
    UNION ALL
    SELECT 'ach:battle_vote_given:' || id || ':' || user_id, user_id, 'battle_votes_given', 1 FROM votes
    UNION ALL
    SELECT 'ach:battle_vote_recv:' || id || ':' || user_id, author_id, 'battle_votes_received', 1 FROM votes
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
WHERE m.metric IN ('battles_published', 'battle_votes_given', 'battle_votes_received');

-- Only grants inserted here reach the balance: after a rollback the old ones are already paid.
WITH granted AS (
    INSERT INTO point_grants (id, user_id, amount, reason, source_key)
    SELECT gen_random_uuid(), ua.user_id, a.reward_points, 'achievement', 'achievement:' || a.id || ':' || ua.user_id
    FROM user_achievements ua
    JOIN achievements a ON a.id = ua.achievement_id
    WHERE a.reward_points > 0 AND a.metric IN ('battles_published', 'battle_votes_given', 'battle_votes_received')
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
WHERE achievement_id IN (SELECT id FROM achievements WHERE metric IN ('battles_published', 'battle_votes_given', 'battle_votes_received'));
DELETE FROM user_achievement_metrics WHERE metric IN ('battles_published', 'battle_votes_given', 'battle_votes_received');
DELETE FROM achievement_metric_events WHERE metric IN ('battles_published', 'battle_votes_given', 'battle_votes_received');
DELETE FROM achievements WHERE metric IN ('battles_published', 'battle_votes_given', 'battle_votes_received');

UPDATE gamification_profiles
SET equipped_background = CASE WHEN equipped_background IN (SELECT code FROM shop_items WHERE reward_only) THEN NULL ELSE equipped_background END,
    equipped_avatar_frame = CASE WHEN equipped_avatar_frame IN (SELECT code FROM shop_items WHERE reward_only) THEN NULL ELSE equipped_avatar_frame END,
    equipped_backdrop = CASE WHEN equipped_backdrop IN (SELECT code FROM shop_items WHERE reward_only) THEN NULL ELSE equipped_backdrop END;
DELETE FROM shop_purchases WHERE item_id IN (SELECT id FROM shop_items WHERE reward_only);
DELETE FROM shop_items WHERE reward_only;
ALTER TABLE shop_items
    DROP CONSTRAINT shop_items_price_chk,
    DROP COLUMN reward_only,
    ADD CONSTRAINT shop_items_price_chk CHECK (price > 0);

DROP INDEX point_grants_user_reason_idx;
-- Exact for prices the Up tripled; prices set since then are divided as well.
UPDATE shop_items SET price = GREATEST(price / 3, 1), updated_at = NOW();
