-- +goose Up
-- review-hub ultimate: battles with 8 options and an end, templates with 100 items and 20 tiers.
-- Free limits live in the application; the database keeps the hard ones.
ALTER TABLE battles
    ADD COLUMN ends_at TIMESTAMPTZ NULL,
    ADD CONSTRAINT battles_ends_at_chk CHECK (ends_at > created_at);

ALTER TABLE battle_options
    DROP CONSTRAINT battle_options_position_chk,
    ADD CONSTRAINT battle_options_position_chk CHECK (position BETWEEN 0 AND 7);
ALTER TABLE list_template_items
    DROP CONSTRAINT list_template_items_position_chk,
    ADD CONSTRAINT list_template_items_position_chk CHECK (position BETWEEN 0 AND 99);
ALTER TABLE list_template_tiers
    DROP CONSTRAINT list_template_tiers_position_chk,
    ADD CONSTRAINT list_template_tiers_position_chk CHECK (position BETWEEN 0 AND 19);
ALTER TABLE list_template_version_items
    DROP CONSTRAINT list_template_version_items_position_chk,
    ADD CONSTRAINT list_template_version_items_position_chk CHECK (position BETWEEN 0 AND 99);
ALTER TABLE list_template_version_tiers
    DROP CONSTRAINT list_template_version_tiers_position_chk,
    ADD CONSTRAINT list_template_version_tiers_position_chk CHECK (position BETWEEN 0 AND 19);
ALTER TABLE list_result_entries
    DROP CONSTRAINT list_result_entries_position_chk,
    ADD CONSTRAINT list_result_entries_position_chk CHECK (position BETWEEN 1 AND 100);

-- +goose Down
-- NOT VALID: bigger rows that already exist stay and do not block the way back.
ALTER TABLE list_result_entries
    DROP CONSTRAINT list_result_entries_position_chk,
    ADD CONSTRAINT list_result_entries_position_chk CHECK (position BETWEEN 1 AND 50) NOT VALID;
ALTER TABLE list_template_version_tiers
    DROP CONSTRAINT list_template_version_tiers_position_chk,
    ADD CONSTRAINT list_template_version_tiers_position_chk CHECK (position BETWEEN 0 AND 9) NOT VALID;
ALTER TABLE list_template_version_items
    DROP CONSTRAINT list_template_version_items_position_chk,
    ADD CONSTRAINT list_template_version_items_position_chk CHECK (position BETWEEN 0 AND 49) NOT VALID;
ALTER TABLE list_template_tiers
    DROP CONSTRAINT list_template_tiers_position_chk,
    ADD CONSTRAINT list_template_tiers_position_chk CHECK (position BETWEEN 0 AND 9) NOT VALID;
ALTER TABLE list_template_items
    DROP CONSTRAINT list_template_items_position_chk,
    ADD CONSTRAINT list_template_items_position_chk CHECK (position BETWEEN 0 AND 49) NOT VALID;
ALTER TABLE battle_options
    DROP CONSTRAINT battle_options_position_chk,
    ADD CONSTRAINT battle_options_position_chk CHECK (position BETWEEN 0 AND 3) NOT VALID;
ALTER TABLE battles DROP COLUMN ends_at;
