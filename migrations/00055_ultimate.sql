-- +goose Up
-- One row per paid period of review-hub ultimate. Money records outlive account cleanup: no cascade.
CREATE TABLE ultimate_payments (
    provider TEXT NOT NULL,
    payment_id TEXT NOT NULL,
    subscription_id UUID NULL,
    user_id UUID NOT NULL REFERENCES users (id),
    telegram_id BIGINT NULL,
    amount INT NOT NULL,
    currency TEXT NOT NULL,
    paid_at TIMESTAMPTZ NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    refunded_at TIMESTAMPTZ NULL,
    PRIMARY KEY (provider, payment_id),
    CONSTRAINT ultimate_payments_provider_chk CHECK (
        (provider = 'stars' AND currency = 'XTR' AND subscription_id IS NOT NULL AND telegram_id IS NOT NULL)
        OR (provider = 'yookassa' AND currency = 'RUB')
    ),
    CONSTRAINT ultimate_payments_amount_chk CHECK (amount > 0),
    CONSTRAINT ultimate_payments_period_chk CHECK (expires_at > paid_at)
);
CREATE INDEX ultimate_payments_active_idx ON ultimate_payments (user_id, expires_at) WHERE refunded_at IS NULL;
CREATE INDEX ultimate_payments_subscription_idx ON ultimate_payments (subscription_id, paid_at);

-- A day of grace covers a late renewal.
CREATE VIEW ultimate_users AS
SELECT DISTINCT user_id FROM ultimate_payments
WHERE refunded_at IS NULL AND expires_at > now() - interval '1 day';

ALTER TABLE shop_items
    ADD COLUMN ultimate_only BOOLEAN NOT NULL DEFAULT FALSE,
    DROP CONSTRAINT shop_items_kind_chk,
    ADD CONSTRAINT shop_items_kind_chk CHECK (kind IN ('background', 'avatar_frame', 'backdrop', 'nameplate', 'badge')),
    DROP CONSTRAINT shop_items_price_chk,
    ADD CONSTRAINT shop_items_price_chk CHECK (
        NOT (reward_only AND ultimate_only)
        AND CASE WHEN reward_only OR ultimate_only THEN price = 0 ELSE price > 0 END
    );

ALTER TABLE gamification_profiles
    ADD COLUMN equipped_nameplate TEXT NULL,
    ADD COLUMN equipped_badge TEXT NULL,
    ADD CONSTRAINT gamification_profiles_nameplate_chk CHECK (
        equipped_nameplate IS NULL OR equipped_nameplate ~ '^[a-z0-9][a-z0-9_-]{0,63}$'
    ),
    ADD CONSTRAINT gamification_profiles_badge_chk CHECK (
        equipped_badge IS NULL OR equipped_badge ~ '^[a-z0-9][a-z0-9_-]{0,63}$'
    );

-- Equipped items as others see them: Ultimate ones are hidden, not unequipped, without a subscription.
CREATE VIEW author_cosmetics AS
SELECT p.user_id,
    CASE WHEN p.equipped_background = ANY (h.codes) THEN NULL ELSE p.equipped_background END AS background,
    CASE WHEN p.equipped_avatar_frame = ANY (h.codes) THEN NULL ELSE p.equipped_avatar_frame END AS avatar_frame,
    CASE WHEN p.equipped_backdrop = ANY (h.codes) THEN NULL ELSE p.equipped_backdrop END AS backdrop,
    CASE WHEN p.equipped_nameplate = ANY (h.codes) THEN NULL ELSE p.equipped_nameplate END AS nameplate,
    CASE WHEN p.equipped_badge = ANY (h.codes) THEN NULL ELSE p.equipped_badge END AS badge
FROM gamification_profiles p
CROSS JOIN LATERAL (
    SELECT CASE WHEN EXISTS (SELECT 1 FROM ultimate_users u WHERE u.user_id = p.user_id)
        THEN '{}'::text[]
        ELSE ARRAY(SELECT code FROM shop_items WHERE ultimate_only) END AS codes
) h;

INSERT INTO shop_items (id, code, kind, title, price, sort_order, ultimate_only) VALUES
    ('c0000001-0001-4000-8000-000000000001', 'ultimate_emerald_frame', 'avatar_frame', 'Emerald frame', 0, 9000, TRUE),
    ('c0000001-0001-4000-8000-000000000002', 'ultimate_emerald_background', 'background', 'Emerald background', 0, 9001, TRUE),
    ('c0000001-0001-4000-8000-000000000003', 'ultimate_emerald_backdrop', 'backdrop', 'Emerald backdrop', 0, 9002, TRUE),
    ('c0000001-0001-4000-8000-000000000004', 'ultimate_emerald_nameplate', 'nameplate', 'Emerald nameplate', 0, 9003, TRUE),
    ('c0000001-0001-4000-8000-000000000005', 'ultimate_sapphire_frame', 'avatar_frame', 'Sapphire frame', 0, 9004, TRUE),
    ('c0000001-0001-4000-8000-000000000006', 'ultimate_sapphire_background', 'background', 'Sapphire background', 0, 9005, TRUE),
    ('c0000001-0001-4000-8000-000000000007', 'ultimate_sapphire_backdrop', 'backdrop', 'Sapphire backdrop', 0, 9006, TRUE),
    ('c0000001-0001-4000-8000-000000000008', 'ultimate_sapphire_nameplate', 'nameplate', 'Sapphire nameplate', 0, 9007, TRUE),
    ('c0000001-0001-4000-8000-000000000009', 'ultimate_amethyst_frame', 'avatar_frame', 'Amethyst frame', 0, 9008, TRUE),
    ('c0000001-0001-4000-8000-00000000000a', 'ultimate_amethyst_background', 'background', 'Amethyst background', 0, 9009, TRUE),
    ('c0000001-0001-4000-8000-00000000000b', 'ultimate_amethyst_backdrop', 'backdrop', 'Amethyst backdrop', 0, 9010, TRUE),
    ('c0000001-0001-4000-8000-00000000000c', 'ultimate_amethyst_nameplate', 'nameplate', 'Amethyst nameplate', 0, 9011, TRUE),
    ('c0000001-0001-4000-8000-00000000000d', 'badge_manga', 'badge', 'Manga badge', 0, 9012, TRUE),
    ('c0000001-0001-4000-8000-00000000000e', 'badge_manhwa', 'badge', 'Manhwa badge', 0, 9013, TRUE),
    ('c0000001-0001-4000-8000-00000000000f', 'badge_manhua', 'badge', 'Manhua badge', 0, 9014, TRUE),
    ('c0000001-0001-4000-8000-000000000010', 'badge_light_novel', 'badge', 'Light novel badge', 0, 9015, TRUE),
    ('c0000001-0001-4000-8000-000000000011', 'badge_comic', 'badge', 'Comic badge', 0, 9016, TRUE),
    ('c0000001-0001-4000-8000-000000000012', 'badge_book', 'badge', 'Book badge', 0, 9017, TRUE),
    ('c0000001-0001-4000-8000-000000000013', 'badge_series', 'badge', 'Series badge', 0, 9018, TRUE),
    ('c0000001-0001-4000-8000-000000000014', 'badge_movie', 'badge', 'Movie badge', 0, 9019, TRUE),
    ('c0000001-0001-4000-8000-000000000015', 'badge_dorama', 'badge', 'Dorama badge', 0, 9020, TRUE),
    ('c0000001-0001-4000-8000-000000000016', 'badge_anime_series', 'badge', 'Anime series badge', 0, 9021, TRUE),
    ('c0000001-0001-4000-8000-000000000017', 'badge_anime_movie', 'badge', 'Anime movie badge', 0, 9022, TRUE),
    ('c0000001-0001-4000-8000-000000000018', 'badge_cartoon_series', 'badge', 'Cartoon series badge', 0, 9023, TRUE),
    ('c0000001-0001-4000-8000-000000000019', 'badge_cartoon_movie', 'badge', 'Cartoon movie badge', 0, 9024, TRUE),
    ('c0000001-0001-4000-8000-00000000001a', 'badge_game', 'badge', 'Game badge', 0, 9025, TRUE);

-- +goose Down
-- This loses every payment record: export ultimate_payments first if money was ever taken.
DROP VIEW author_cosmetics;
DROP VIEW ultimate_users;

UPDATE gamification_profiles
SET equipped_background = CASE WHEN equipped_background IN (SELECT code FROM shop_items WHERE ultimate_only) THEN NULL ELSE equipped_background END,
    equipped_avatar_frame = CASE WHEN equipped_avatar_frame IN (SELECT code FROM shop_items WHERE ultimate_only) THEN NULL ELSE equipped_avatar_frame END,
    equipped_backdrop = CASE WHEN equipped_backdrop IN (SELECT code FROM shop_items WHERE ultimate_only) THEN NULL ELSE equipped_backdrop END;
DELETE FROM shop_purchases WHERE item_id IN (SELECT id FROM shop_items WHERE ultimate_only);
DELETE FROM shop_items WHERE ultimate_only;

ALTER TABLE gamification_profiles
    DROP COLUMN equipped_nameplate,
    DROP COLUMN equipped_badge;

ALTER TABLE shop_items
    DROP CONSTRAINT shop_items_kind_chk,
    ADD CONSTRAINT shop_items_kind_chk CHECK (kind IN ('background', 'avatar_frame', 'backdrop')),
    DROP CONSTRAINT shop_items_price_chk,
    DROP COLUMN ultimate_only,
    ADD CONSTRAINT shop_items_price_chk CHECK (CASE WHEN reward_only THEN price = 0 ELSE price > 0 END);

DROP TABLE ultimate_payments;
