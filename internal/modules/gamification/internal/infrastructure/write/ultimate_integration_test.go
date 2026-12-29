package write_test

import (
	"errors"
	"testing"

	"github.com/google/uuid"

	"review-api/internal/modules/gamification/contract"
	"review-api/internal/modules/gamification/internal/application/command"
	"review-api/internal/modules/gamification/internal/application/ports"
	"review-api/internal/modules/gamification/internal/application/query"
	"review-api/internal/modules/gamification/internal/infrastructure/read"
	"review-api/internal/modules/gamification/internal/infrastructure/write"
	"review-api/internal/platform/transaction"
)

func TestUltimateItems(t *testing.T) {
	d := newTestDB(t)
	d.up(55)
	repo := write.NewRepository(d.pool)
	reader := read.NewRepository(d.pool)
	tx := transaction.NewPgxManager(d.pool)
	equip := command.NewEquipHandler(repo, tx)
	purchase := command.NewPurchaseHandler(repo, tx)

	user := d.user(1)
	d.exec(`INSERT INTO gamification_profiles (user_id, points_balance) VALUES ($1, 1000)`, user)
	d.exec(`INSERT INTO shop_items (id, code, kind, title, price) VALUES (gen_random_uuid(), 'gold', 'avatar_frame', 'Gold', 50)`)

	slots := []struct {
		code string
		in   func(*string) command.EquipInput
		got  func(ports.Profile) string
	}{
		{"ultimate_emerald_background", func(c *string) command.EquipInput { return command.EquipInput{Background: c} },
			func(p ports.Profile) string { return p.EquippedBackground }},
		{"ultimate_emerald_frame", func(c *string) command.EquipInput { return command.EquipInput{AvatarFrame: c} },
			func(p ports.Profile) string { return p.EquippedAvatarFrame }},
		{"ultimate_emerald_backdrop", func(c *string) command.EquipInput { return command.EquipInput{Backdrop: c} },
			func(p ports.Profile) string { return p.EquippedBackdrop }},
		{"ultimate_emerald_nameplate", func(c *string) command.EquipInput { return command.EquipInput{Nameplate: c} },
			func(p ports.Profile) string { return p.EquippedNameplate }},
		{"badge_manga", func(c *string) command.EquipInput { return command.EquipInput{Badge: c} },
			func(p ports.Profile) string { return p.EquippedBadge }},
	}

	// Without a subscription nothing Ultimate can be bought or put on.
	for _, s := range slots {
		var item uuid.UUID
		if err := d.pool.QueryRow(d.ctx, `SELECT id FROM shop_items WHERE code = $1`, s.code).Scan(&item); err != nil {
			t.Fatal(err)
		}
		if err := purchase.Handle(d.ctx, user, item); !errors.Is(err, contract.ErrNotFound) {
			t.Errorf("%s: purchase = %v", s.code, err)
		}
		if _, err := equip.Handle(d.ctx, user, s.in(&s.code)); !errors.Is(err, contract.ErrNotOwned) {
			t.Errorf("%s: equip = %v", s.code, err)
		}
		if _, err := equip.Handle(d.ctx, user, s.in(new(""))); err != nil {
			t.Errorf("%s: take off = %v", s.code, err)
		}
	}
	if n, b := d.count(`SELECT COUNT(*) FROM shop_purchases`), d.balance(user); n != 0 || b != 1000 {
		t.Fatalf("after purchase: owned %d, balance %d", n, b)
	}

	d.exec(`INSERT INTO ultimate_payments (provider, payment_id, user_id, amount, currency, paid_at, expires_at)
		VALUES ('yookassa', 'p1', $1, 9900, 'RUB', now() - interval '30 days', now() + interval '1 day')`, user)
	for _, s := range slots {
		if p, err := equip.Handle(d.ctx, user, s.in(&s.code)); err != nil || s.got(p) != s.code {
			t.Fatalf("%s: equip = %+v, %v", s.code, p, err)
		}
	}
	if _, err := equip.Handle(d.ctx, user, command.EquipInput{Nameplate: new("badge_manga")}); !errors.Is(err, contract.ErrNotOwned) {
		t.Fatalf("badge as nameplate = %v", err)
	}
	cosmetics := query.NewCosmeticsHandler(reader)
	if c, err := cosmetics.Handle(d.ctx, user); err != nil || c.Badge != contract.CosmeticURL("badge_manga") {
		t.Fatalf("active cosmetics = %+v, %v", c, err)
	}

	d.exec(`UPDATE ultimate_payments SET expires_at = now() - interval '25 hours' WHERE user_id = $1`, user)
	me, err := reader.GetMe(d.ctx, user)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range slots {
		if got := s.got(me.Profile); got != "" {
			t.Errorf("expired me: %s is shown", got)
		}
	}
	if me.PointsBalance != 1000 {
		t.Errorf("expired me: balance = %d", me.PointsBalance)
	}
	if c, err := cosmetics.Handle(d.ctx, user); err != nil || c != (contract.Cosmetics{}) {
		t.Errorf("expired cosmetics = %+v, %v", c, err)
	}
	d.exec(`INSERT INTO shop_purchases (user_id, item_id) SELECT $1, id FROM shop_items WHERE code = 'gold'`, user)
	p, err := equip.Handle(d.ctx, user, command.EquipInput{AvatarFrame: new("gold")})
	if err != nil {
		t.Fatal(err)
	}
	if want := (ports.Profile{UserID: user, PointsBalance: 1000, EquippedAvatarFrame: "gold"}); p != want {
		t.Errorf("expired equip = %+v, want %+v", p, want)
	}
	if n := d.count(`SELECT COUNT(*) FROM gamification_profiles WHERE user_id = $1
		AND equipped_background = 'ultimate_emerald_background' AND equipped_backdrop = 'ultimate_emerald_backdrop'
		AND equipped_nameplate = 'ultimate_emerald_nameplate' AND equipped_badge = 'badge_manga'`, user); n != 1 {
		t.Error("stored choice must survive the expiry")
	}

	// Ultimate items sit high in the list; new ordinary items go before them.
	if next, err := repo.NextSort(d.ctx); err != nil || next != 10 {
		t.Fatalf("next sort = %d, %v", next, err)
	}
	items, err := reader.ListItems(d.ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	ultimate := 0
	for _, item := range items {
		if item.UltimateOnly {
			ultimate++
			var field contract.FieldError
			if _, err := command.NewUpdateShopItemHandler(repo, nil).Handle(d.ctx, item.ID, nil, new(5), nil, nil); !errors.As(err, &field) {
				t.Fatalf("%s: price = %v", item.Code, err)
			}
		}
	}
	if ultimate != 26 {
		t.Fatalf("ultimate items listed = %d", ultimate)
	}
}
