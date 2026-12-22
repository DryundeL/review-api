-- +goose Up
-- user_completions becomes the user's library: any status, not only completed works. The name stays
-- because the previous binary keeps inserting its three columns while a deploy is running; the
-- defaults below make such a row a completed entry.
ALTER TABLE user_completions
    ADD COLUMN status TEXT NOT NULL DEFAULT 'completed',
    ADD COLUMN progress INTEGER,
    ADD COLUMN rating SMALLINT,
    ADD COLUMN started_at TIMESTAMPTZ,
    ADD COLUMN completed_at TIMESTAMPTZ DEFAULT NOW(),
    ADD COLUMN updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW();

UPDATE user_completions SET completed_at = created_at, updated_at = created_at;

ALTER TABLE user_completions
    ADD CONSTRAINT user_completions_status_chk CHECK (status IN ('planned', 'in_progress', 'completed', 'dropped')),
    ADD CONSTRAINT user_completions_progress_chk CHECK (progress BETWEEN 0 AND 100000),
    ADD CONSTRAINT user_completions_rating_chk CHECK (rating BETWEEN 1 AND 10),
    ADD CONSTRAINT user_completions_completed_chk CHECK ((status = 'completed') = (completed_at IS NOT NULL));

CREATE INDEX user_completions_user_updated_idx ON user_completions (user_id, updated_at DESC, reviewable_id DESC);
CREATE INDEX user_completions_user_status_idx ON user_completions (user_id, status, updated_at DESC, reviewable_id DESC);

-- One row per change of an entry; from_status is NULL when the change created it. The from_*_at
-- columns let a quickly undone change give the entry its dates back.
-- Removing an entry removes its history.
CREATE TABLE library_events (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id UUID NOT NULL,
    reviewable_type TEXT NOT NULL,
    reviewable_id UUID NOT NULL,
    from_status TEXT,
    to_status TEXT NOT NULL,
    from_progress INTEGER,
    to_progress INTEGER,
    from_rating SMALLINT,
    to_rating SMALLINT,
    from_started_at TIMESTAMPTZ,
    from_completed_at TIMESTAMPTZ,
    from_updated_at TIMESTAMPTZ,
    source TEXT NOT NULL,
    occurred_at TIMESTAMPTZ NOT NULL,
    CONSTRAINT library_events_source_chk CHECK (source IN ('user', 'review', 'backfill')),
    CONSTRAINT library_events_entry_fkey FOREIGN KEY (user_id, reviewable_type, reviewable_id)
        REFERENCES user_completions (user_id, reviewable_type, reviewable_id) ON DELETE CASCADE
);
CREATE INDEX library_events_user_occurred_idx ON library_events (user_id, occurred_at);
CREATE INDEX library_events_entry_idx ON library_events (user_id, reviewable_type, reviewable_id, id DESC);

INSERT INTO library_events (user_id, reviewable_type, reviewable_id, to_status, source, occurred_at)
SELECT user_id, reviewable_type, reviewable_id, 'completed', 'backfill', created_at FROM user_completions;

-- +goose Down
-- Loses tracker data: only completed entries fit the previous schema.
DROP TABLE library_events;
DELETE FROM user_completions WHERE status <> 'completed';
DROP INDEX user_completions_user_updated_idx;
DROP INDEX user_completions_user_status_idx;
ALTER TABLE user_completions
    DROP COLUMN status,
    DROP COLUMN progress,
    DROP COLUMN rating,
    DROP COLUMN started_at,
    DROP COLUMN completed_at,
    DROP COLUMN updated_at;
