-- +goose Up
-- Unlocked achievements notify their owner. Those unlocked before this migration are not announced.
INSERT INTO notification_types (name, title, text, title_en, text_en) VALUES
    ('achievement', 'Достижения', 'Когда вы получаете достижение', 'Achievements', 'When you unlock an achievement');

ALTER TABLE user_notification_settings
    ADD COLUMN achievement_enabled BOOLEAN NOT NULL DEFAULT TRUE;

-- +goose Down
DELETE FROM notifications WHERE type_name = 'achievement';
DELETE FROM notification_actors WHERE group_key LIKE 'achievement:%';
DELETE FROM notification_types WHERE name = 'achievement';
ALTER TABLE user_notification_settings DROP COLUMN achievement_enabled;
