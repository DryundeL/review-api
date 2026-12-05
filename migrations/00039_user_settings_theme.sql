-- +goose Up
ALTER TABLE user_settings
    ADD COLUMN theme TEXT NOT NULL DEFAULT 'system'
        CONSTRAINT user_settings_theme_check CHECK (theme IN ('system', 'dark', 'light'));

-- +goose Down
ALTER TABLE user_settings DROP COLUMN theme;
