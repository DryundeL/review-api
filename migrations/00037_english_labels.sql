-- +goose Up
-- English variants of system reference texts. NULL means "no translation": the API falls back to
-- the Russian value. User content (reviews, catalog titles, lists) is not translated.
ALTER TABLE review_types ADD COLUMN label_en TEXT NULL;
ALTER TABLE review_types ADD CONSTRAINT review_types_label_en_chk CHECK (
    label_en IS NULL OR char_length(label_en) BETWEEN 1 AND 64
);

ALTER TABLE report_reasons ADD COLUMN label_en TEXT NULL;
ALTER TABLE report_reasons ADD CONSTRAINT report_reasons_label_en_chk CHECK (
    label_en IS NULL OR char_length(label_en) BETWEEN 1 AND 64
);

ALTER TABLE notification_types ADD COLUMN title_en TEXT NULL;
ALTER TABLE notification_types ADD COLUMN text_en TEXT NULL;
ALTER TABLE notification_types ADD CONSTRAINT notification_types_title_en_chk CHECK (
    title_en IS NULL OR char_length(title_en) BETWEEN 1 AND 64
);
ALTER TABLE notification_types ADD CONSTRAINT notification_types_text_en_chk CHECK (
    text_en IS NULL OR char_length(text_en) BETWEEN 1 AND 256
);

UPDATE review_types AS t SET label_en = v.label_en
FROM (VALUES
    ('manga', 'Manga'),
    ('manhwa', 'Manhwa'),
    ('manhua', 'Manhua'),
    ('light_novel', 'Light novel'),
    ('comic', 'Comic'),
    ('book', 'Book'),
    ('series', 'TV series'),
    ('movie', 'Movie'),
    ('dorama', 'Drama'),
    ('anime_series', 'Anime series'),
    ('anime_movie', 'Anime movie'),
    ('cartoon_series', 'Animated series'),
    ('cartoon_movie', 'Animated movie'),
    ('game', 'Game')
) AS v (code, label_en)
WHERE t.code = v.code;

UPDATE report_reasons AS r SET label_en = v.label_en
FROM (VALUES
    ('spam', 'Spam'),
    ('abuse', 'Insults / toxicity'),
    ('spoiler', 'Unmarked spoilers'),
    ('wrong_title', 'Wrong title / deception'),
    ('illegal', 'Prohibited content'),
    ('other', 'Other')
) AS v (code, label_en)
WHERE r.code = v.code;

UPDATE notification_types AS n SET title_en = v.title_en, text_en = v.text_en
FROM (VALUES
    ('like', 'Like', 'New like on your review'),
    ('follow', 'Follower', 'New follower'),
    ('follow_request', 'Follow request', 'New follow request'),
    ('comment', 'Comment', 'New comment on your review'),
    ('comment_reply', 'Reply', 'New reply to your comment')
) AS v (name, title_en, text_en)
WHERE n.name = v.name;

-- +goose Down
ALTER TABLE notification_types DROP COLUMN IF EXISTS text_en;
ALTER TABLE notification_types DROP COLUMN IF EXISTS title_en;
ALTER TABLE report_reasons DROP COLUMN IF EXISTS label_en;
ALTER TABLE review_types DROP COLUMN IF EXISTS label_en;
