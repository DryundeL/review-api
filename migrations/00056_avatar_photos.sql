-- +goose Up
-- Custom avatars and photos in reviews. An image that lost its last user is released and
-- removed by the worker a day later; removed_at marks an image taken down by an admin.
ALTER TABLE media_images
    ADD COLUMN released_at TIMESTAMPTZ NULL,
    ADD COLUMN removed_at TIMESTAMPTZ NULL;

ALTER TABLE users
    ADD COLUMN avatar_image_id UUID NULL REFERENCES media_images (id) ON DELETE SET NULL;

-- The photo to show for a user: the custom avatar while the subscription lasts, else the Telegram one.
-- shortcut: /storage is MEDIA_PUBLIC_PREFIX written out, replace the function if the prefix ever changes.
-- +goose StatementBegin
CREATE FUNCTION user_photo(u users) RETURNS TEXT LANGUAGE sql STABLE AS $$
    SELECT COALESCE(
        (SELECT '/storage/' || m.storage_key FROM media_images m
         WHERE m.id = u.avatar_image_id AND m.removed_at IS NULL
           AND EXISTS (SELECT 1 FROM ultimate_users s WHERE s.user_id = u.id)),
        u.photo_url)
$$;
-- +goose StatementEnd

-- +goose Down
DROP FUNCTION user_photo(users);
ALTER TABLE users DROP COLUMN avatar_image_id;
ALTER TABLE media_images DROP COLUMN removed_at, DROP COLUMN released_at;
