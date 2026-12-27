-- +goose Up
-- A notification stores facts, and its texts are built on read. title and body stay only for rows
-- written before this migration and are no longer read.
ALTER TABLE notifications
    ALTER COLUMN title DROP NOT NULL,
    ALTER COLUMN body DROP NOT NULL,
    ADD COLUMN subject TEXT NULL,
    ADD COLUMN excerpt TEXT NULL,
    -- People in the card, for battle_vote the votes in the battle.
    ADD COLUMN total INT NOT NULL DEFAULT 1,
    -- Like review_id, these navigation IDs are snapshots, not foreign keys.
    ADD COLUMN result_id UUID NULL,
    ADD COLUMN battle_id UUID NULL,
    -- Events with the same key share one card until it is read. NULL: never grouped.
    ADD COLUMN group_key TEXT NULL,
    ADD CONSTRAINT notifications_total_chk CHECK (total >= 1),
    ADD CONSTRAINT notifications_subject_chk CHECK (char_length(subject) BETWEEN 1 AND 256),
    ADD CONSTRAINT notifications_excerpt_chk CHECK (char_length(excerpt) BETWEEN 1 AND 140);

CREATE UNIQUE INDEX notifications_unread_group_uidx ON notifications (user_id, group_key)
    WHERE read_at IS NULL AND group_key IS NOT NULL;

-- Who was already counted: the same person never notifies twice about the same object.
CREATE TABLE notification_actors (
    user_id UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    group_key TEXT NOT NULL,
    actor_id UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (user_id, group_key, actor_id)
);

-- Earlier cards stay separate, but get a title and take part in the repeat check.
UPDATE notifications n SET subject = r.title FROM reviews r WHERE r.id = n.review_id;

INSERT INTO notification_actors (user_id, group_key, actor_id, created_at)
SELECT user_id, CASE type_name WHEN 'like' THEN 'like:' || review_id ELSE 'follow' END, actor_id, MAX(created_at)
FROM notifications
WHERE actor_id IS NOT NULL AND (type_name = 'follow' OR (type_name = 'like' AND review_id IS NOT NULL))
GROUP BY 1, 2, 3;

INSERT INTO notification_types (name, title, text) VALUES
    ('list_like', '-', '-'),
    ('battle_vote', '-', '-'),
    ('follow_approved', '-', '-');

ALTER TABLE user_notification_settings
    ADD COLUMN list_like_enabled BOOLEAN NOT NULL DEFAULT TRUE,
    ADD COLUMN battle_vote_enabled BOOLEAN NOT NULL DEFAULT TRUE,
    ADD COLUMN follow_approved_enabled BOOLEAN NOT NULL DEFAULT TRUE;

-- These texts are only the labels of the switches now.
UPDATE notification_types AS n
SET title = v.title, text = v.text, title_en = v.title_en, text_en = v.text_en, updated_at = NOW()
FROM (VALUES
    ('like', 'Лайки обзоров', 'Когда вашему обзору ставят лайк', 'Review likes', 'When someone likes your review'),
    ('list_like', 'Лайки топов', 'Когда вашему топу ставят лайк', 'Top likes', 'When someone likes your top'),
    ('battle_vote', 'Голоса в битвах', 'Когда голосуют в вашей битве', 'Battle votes', 'When someone votes in your battle'),
    ('comment', 'Комментарии', 'Когда комментируют ваш обзор', 'Comments', 'When someone comments on your review'),
    ('comment_reply', 'Ответы', 'Когда отвечают на ваш комментарий', 'Replies', 'When someone replies to your comment'),
    ('follow', 'Новые подписчики', 'Когда на вас подписываются', 'New followers', 'When someone follows you'),
    ('follow_request', 'Заявки на подписку', 'Когда хотят подписаться на ваш закрытый профиль', 'Follow requests', 'When someone asks to follow your private profile'),
    ('follow_approved', 'Принятые заявки', 'Когда вашу заявку на подписку принимают', 'Accepted requests', 'When your follow request is accepted')
) AS v (name, title, text, title_en, text_en)
WHERE n.name = v.name;

-- +goose Down
DELETE FROM notifications WHERE type_name IN ('list_like', 'battle_vote', 'follow_approved');
DELETE FROM notification_types WHERE name IN ('list_like', 'battle_vote', 'follow_approved');
ALTER TABLE user_notification_settings
    DROP COLUMN list_like_enabled,
    DROP COLUMN battle_vote_enabled,
    DROP COLUMN follow_approved_enabled;

UPDATE notification_types AS n
SET title = v.title, text = v.text, title_en = v.title_en, text_en = v.text_en, updated_at = NOW()
FROM (VALUES
    ('like', 'Лайк', 'Новый лайк на ваш обзор', 'Like', 'New like on your review'),
    ('follow', 'Подписка', 'Новый подписчик', 'Follower', 'New follower'),
    ('follow_request', 'Запрос на подписку', 'Новый запрос на подписку', 'Follow request', 'New follow request'),
    ('comment', 'Комментарий', 'Новый комментарий к вашему обзору', 'Comment', 'New comment on your review'),
    ('comment_reply', 'Ответ на комментарий', 'Новый ответ на ваш комментарий', 'Reply', 'New reply to your comment')
) AS v (name, title, text, title_en, text_en)
WHERE n.name = v.name;

UPDATE notifications n SET title = COALESCE(n.title, t.title), body = COALESCE(n.body, t.text)
FROM notification_types t
WHERE t.name = n.type_name AND (n.title IS NULL OR n.body IS NULL);

DROP TABLE notification_actors;
DROP INDEX notifications_unread_group_uidx;
ALTER TABLE notifications
    DROP COLUMN group_key,
    DROP COLUMN battle_id,
    DROP COLUMN result_id,
    DROP COLUMN total,
    DROP COLUMN excerpt,
    DROP COLUMN subject,
    ALTER COLUMN title SET NOT NULL,
    ALTER COLUMN body SET NOT NULL;
