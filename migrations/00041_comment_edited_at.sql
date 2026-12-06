-- +goose Up
-- Comments can be edited by their author; edited_at marks the last change of the text.
-- NULL means the comment was never edited. Existing rows stay unedited.

ALTER TABLE review_comments
    ADD COLUMN edited_at TIMESTAMPTZ,
    ADD CONSTRAINT review_comments_edited_at_chk CHECK (edited_at IS NULL OR edited_at >= created_at);

ALTER TABLE list_result_comments
    ADD COLUMN edited_at TIMESTAMPTZ,
    ADD CONSTRAINT list_result_comments_edited_at_chk CHECK (edited_at IS NULL OR edited_at >= created_at);

-- +goose Down
ALTER TABLE list_result_comments DROP COLUMN IF EXISTS edited_at;
ALTER TABLE review_comments DROP COLUMN IF EXISTS edited_at;
