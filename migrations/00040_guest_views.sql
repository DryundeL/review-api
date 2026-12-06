-- +goose Up
-- Views of guests (no account) on reviews and list results. A guest is the random
-- X-Visitor-Id the client keeps; one row per visitor, the same model as review_views.
-- No IP or other personal data is stored.

CREATE TABLE review_guest_views (
    review_id UUID NOT NULL REFERENCES reviews (id) ON DELETE CASCADE,
    visitor_id UUID NOT NULL,
    viewed_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (review_id, visitor_id)
);

CREATE TABLE list_result_guest_views (
    result_id UUID NOT NULL REFERENCES list_results (id) ON DELETE CASCADE,
    visitor_id UUID NOT NULL,
    viewed_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (result_id, visitor_id)
);

-- +goose Down
DROP TABLE IF EXISTS list_result_guest_views;
DROP TABLE IF EXISTS review_guest_views;
