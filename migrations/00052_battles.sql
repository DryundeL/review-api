-- +goose Up
-- "Battles": one question, 2-4 options, one vote per user. A battle is immutable once published;
-- authors can only delete it (deleted_at). Option titles and image URLs are copies, so later
-- catalog edits do not change a battle. Works live in per-type tables, hence no foreign key.
CREATE TABLE battles (
    id UUID PRIMARY KEY,
    author_id UUID NOT NULL REFERENCES users (id),
    question TEXT NOT NULL,
    votes_count INT NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    deleted_at TIMESTAMPTZ NULL,
    moderation_hidden_at TIMESTAMPTZ NULL,
    CONSTRAINT battles_question_chk CHECK (char_length(question) BETWEEN 1 AND 150),
    CONSTRAINT battles_votes_count_chk CHECK (votes_count >= 0)
);

CREATE INDEX battles_public_idx ON battles (created_at DESC, id DESC)
    WHERE deleted_at IS NULL AND moderation_hidden_at IS NULL;
-- Feed sorts by counters rank battles by votes.
CREATE INDEX battles_votes_idx ON battles (votes_count DESC, created_at DESC, id DESC)
    WHERE deleted_at IS NULL AND moderation_hidden_at IS NULL;
-- Profile tab and the daily quota, which counts deleted battles too.
CREATE INDEX battles_author_idx ON battles (author_id, created_at DESC, id DESC);

CREATE TABLE battle_options (
    battle_id UUID NOT NULL REFERENCES battles (id) ON DELETE CASCADE,
    id UUID NOT NULL,
    position SMALLINT NOT NULL,
    title TEXT NOT NULL,
    image_url TEXT NOT NULL,
    image_id UUID NULL REFERENCES media_images (id),
    media_object_type TEXT NULL,
    media_object_id UUID NULL,
    votes_count INT NOT NULL DEFAULT 0,
    PRIMARY KEY (battle_id, id),
    CONSTRAINT battle_options_position_key UNIQUE (battle_id, position),
    CONSTRAINT battle_options_position_chk CHECK (position BETWEEN 0 AND 3),
    CONSTRAINT battle_options_title_chk CHECK (char_length(title) BETWEEN 1 AND 150),
    CONSTRAINT battle_options_image_url_chk CHECK (char_length(image_url) BETWEEN 1 AND 2048),
    CONSTRAINT battle_options_work_chk CHECK ((media_object_type IS NULL) = (media_object_id IS NULL)),
    CONSTRAINT battle_options_votes_count_chk CHECK (votes_count >= 0)
);

CREATE TABLE battle_votes (
    battle_id UUID NOT NULL REFERENCES battles (id) ON DELETE CASCADE,
    user_id UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    option_id UUID NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (battle_id, user_id),
    CONSTRAINT battle_votes_option_fkey FOREIGN KEY (battle_id, option_id)
        REFERENCES battle_options (battle_id, id) ON DELETE CASCADE
);

CREATE TABLE battle_reports (
    id UUID PRIMARY KEY,
    battle_id UUID NOT NULL REFERENCES battles (id),
    reporter_id UUID NOT NULL REFERENCES users (id),
    reason_code TEXT NOT NULL REFERENCES report_reasons (code),
    status TEXT NOT NULL DEFAULT 'open',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    resolved_at TIMESTAMPTZ NULL,
    CONSTRAINT battle_reports_status_chk CHECK (status IN ('open', 'resolved')),
    CONSTRAINT battle_reports_resolved_chk CHECK ((status = 'resolved') = (resolved_at IS NOT NULL))
);

CREATE UNIQUE INDEX battle_reports_open_uidx ON battle_reports (battle_id, reporter_id) WHERE status = 'open';
CREATE INDEX battle_reports_open_idx ON battle_reports (created_at, id) WHERE status = 'open';

-- +goose Down
DROP TABLE IF EXISTS battle_reports;
DROP TABLE IF EXISTS battle_votes;
DROP TABLE IF EXISTS battle_options;
DROP TABLE IF EXISTS battles;
