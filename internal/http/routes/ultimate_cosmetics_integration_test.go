package routes

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/labstack/echo/v4"

	authcontract "review-api/internal/modules/auth/contract"
	battlesmodule "review-api/internal/modules/battles"
	billingmodule "review-api/internal/modules/billing"
	catalogmodule "review-api/internal/modules/catalog"
	feedmodule "review-api/internal/modules/feed"
	gamificationmodule "review-api/internal/modules/gamification"
	listsmodule "review-api/internal/modules/lists"
	mediamodule "review-api/internal/modules/media"
	notificationsmodule "review-api/internal/modules/notifications"
	reviewsmodule "review-api/internal/modules/reviews"
	searchmodule "review-api/internal/modules/search"
	socialmodule "review-api/internal/modules/social"
	usersmodule "review-api/internal/modules/users"
	userscontract "review-api/internal/modules/users/contract"
	"review-api/internal/platform/database"
	"review-api/internal/platform/httpserver"
)

// authorObjects finds every JSON object that describes the user, however it names the id.
func authorObjects(v any, id string) []map[string]any {
	var out []map[string]any
	switch v := v.(type) {
	case map[string]any:
		if _, named := v["username"]; named && (v["id"] == id || v["userId"] == id || v["authorId"] == id) {
			out = append(out, v)
		}
		for _, child := range v {
			out = append(out, authorObjects(child, id)...)
		}
	case []any:
		for _, child := range v {
			out = append(out, authorObjects(child, id)...)
		}
	}
	return out
}

func TestUltimateCosmeticsEverywhere(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is required for PostgreSQL integration test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	root, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	schema := "test_ultimate_" + uuid.New().String()[:8]
	if _, err := root.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if _, err := root.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Error(err)
		}
	}()
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if err := database.MigrateUp(ctx, pool); err != nil {
		t.Fatal(err)
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}

	tokens := map[string]int64{"Bearer alice": 1, "Bearer bob": 2}
	auth := func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			id, ok := tokens[c.Request().Header.Get("Authorization")]
			if !ok {
				return echo.ErrUnauthorized
			}
			identity := authcontract.TelegramIdentity{TelegramID: id}
			c.SetRequest(c.Request().WithContext(authcontract.WithIdentity(c.Request().Context(), identity)))
			return next(c)
		}
	}
	admin := func(next echo.HandlerFunc) echo.HandlerFunc { return next }
	users := usersmodule.New(usersmodule.Dependencies{Pool: pool, Auth: auth})
	ids := make([]uuid.UUID, 2)
	for i, name := range []string{"alice", "bob"} {
		tgID := int64(i + 1)
		if err := users.EnsureUser(ctx, userscontract.TelegramProfile{TelegramID: tgID, FirstName: "User", Username: name, PhotoURL: "https://t.me/" + name + ".jpg"}); err != nil {
			t.Fatal(err)
		}
		if ids[i], err = users.UserID(ctx, tgID); err != nil {
			t.Fatal(err)
		}
	}
	alice, bob := ids[0], ids[1]

	work, review, template, version, result, battle := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	exec(`INSERT INTO manga (id, title, info, poster_url) VALUES ($1, 'Berserk', '{"releaseStatus":"completed"}', 'https://cdn.example/b.jpg')`, work)
	exec(`INSERT INTO reviews (id, author_id, reviewable_type, reviewable_id, title, rating, status)
		VALUES ($1, $2, 'manga', $3, 'Berserk review', 8, 'published')`, review, alice, work)
	exec(`INSERT INTO review_comments (id, review_id, author_id, body, created_at) VALUES (gen_random_uuid(), $1, $2, 'Hi', now())`, review, alice)
	exec(`INSERT INTO list_templates (id, author_id, type_code, title, status, first_published_at)
		VALUES ($1, $2, 'manga', 'Template', 'published', now())`, template, alice)
	exec(`INSERT INTO list_template_versions (id, template_id, revision, author_id, type_code, format, title)
		VALUES ($1, $2, 1, $3, 'manga', 'tiers', 'Template')`, version, template, alice)
	exec(`INSERT INTO list_results (id, author_id, template_id, version_id, title, status, first_published_at)
		VALUES ($1, $2, $3, $4, 'Result', 'published', now())`, result, alice, template, version)
	exec(`INSERT INTO list_result_comments (id, result_id, author_id, body, created_at) VALUES (gen_random_uuid(), $1, $2, 'Hi', now())`, result, alice)
	exec(`INSERT INTO battles (id, author_id, question) VALUES ($1, $2, 'Q')`, battle, alice)
	exec(`INSERT INTO battle_options (battle_id, id, position, title, image_url) VALUES ($1, gen_random_uuid(), 0, 'A', '/a')`, battle)
	exec(`INSERT INTO follows (follower_id, followee_id) VALUES ($1, $2), ($2, $1)`, alice, bob)
	exec(`INSERT INTO follow_requests (follower_id, followee_id) VALUES ($1, $2)`, alice, bob)
	exec(`INSERT INTO gamification_profiles (user_id, equipped_avatar_frame, equipped_backdrop, equipped_nameplate, equipped_badge)
		VALUES ($1, 'frame_gold', 'backdrop_stars', 'ultimate_emerald_nameplate', 'badge_manga')`, alice)
	exec(`INSERT INTO ultimate_payments (provider, payment_id, user_id, amount, currency, paid_at, expires_at)
		VALUES ('yookassa', 'p1', $1, 9900, 'RUB', now() - interval '30 days', now() + interval '1 day')`, alice)
	exec(`INSERT INTO notifications (id, user_id, type_name, title, body, actor_id) VALUES (gen_random_uuid(), $1, 'follow', 't', 'b', $2)`, bob, alice)
	image := func(side int) string {
		id := uuid.New()
		exec(`INSERT INTO media_images (id, owner_id, storage_key, content_type, size_bytes, width, height)
			VALUES ($1::uuid, $2, 'images/' || $1::text || '.webp', 'image/webp', 1000, $3, $3)`, id, alice, side)
		return id.String()
	}

	reviews := reviewsmodule.New(reviewsmodule.Dependencies{Pool: pool, Auth: auth, Users: users})
	catalog := catalogmodule.New(catalogmodule.Dependencies{Pool: pool})
	media := mediamodule.New(mediamodule.Dependencies{Pool: pool, Auth: auth, Users: users, StorageDir: t.TempDir(), PublicPrefix: "/storage", UploadsPerHour: 10})
	lists := listsmodule.New(listsmodule.Dependencies{Pool: pool, Auth: auth, Users: users, Catalog: catalog, Images: media, Reviews: reviews})
	battles := battlesmodule.New(battlesmodule.Dependencies{Pool: pool, Auth: auth, Users: users, Catalog: catalog, Images: media, Reviews: reviews})
	feed := feedmodule.New(feedmodule.Dependencies{Pool: pool, Auth: auth, Users: users})
	search := searchmodule.New(searchmodule.Dependencies{Pool: pool, Auth: auth, Users: users})
	social := socialmodule.New(socialmodule.Dependencies{Pool: pool, Auth: auth, Users: users})
	gamification := gamificationmodule.New(gamificationmodule.Dependencies{Pool: pool, Admin: admin, Auth: auth, Users: users, Reviews: reviews})
	users.SetCosmetics(gamification)
	users.SetAvatarSources(media, billingmodule.New(billingmodule.Dependencies{Pool: pool}))
	notifications := notificationsmodule.New(notificationsmodule.Dependencies{Pool: pool, Auth: auth, Users: users, Reviews: reviews})
	e := echo.New()
	e.HTTPErrorHandler = httpserver.ErrorHandler
	SetupAPIRoutes(e, APIModules{Users: users, Reviews: reviews, Catalog: catalog, Lists: lists, Battles: battles,
		Feed: feed, Search: search, Social: social, Gamification: gamification, Notifications: notifications}, APIOptions{})

	call := func(method, path, token, body string, status int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, "/v1"+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		if rec.Code != status {
			t.Fatalf("%s %s: %d %s, want %d", method, path, rec.Code, rec.Body.String(), status)
		}
		return rec
	}

	const (
		frame     = "/storage/gamification/frame_gold.webp"
		nameplate = "/storage/gamification/ultimate_emerald_nameplate.webp"
		badge     = "/storage/gamification/badge_manga.webp"

		telegramPhoto = "https://t.me/alice.jpg"
	)
	cases := []struct {
		path        string
		authors     int
		noNameplate bool
		// checked where set: not every author object has a backdrop
		backdrop string
		// an actor of a notification has no cosmetics
		photoOnly bool
	}{
		{path: "/feed", authors: 3},
		{path: "/reviews/" + review.String(), authors: 1},
		{path: "/reviews?mediaObjectType=manga&mediaObjectId=" + work.String(), authors: 1},
		{path: "/media-objects/manga/" + work.String() + "/top-reviews", authors: 1},
		{path: "/profiles/" + alice.String() + "/reviews", authors: 1},
		{path: "/reviews/" + review.String() + "/comments", authors: 1},
		{path: "/search?q=Berserk", authors: 1, backdrop: "/storage/gamification/backdrop_stars.webp"},
		{path: "/search?q=alice", authors: 1},
		{path: "/search/trends?tab=authors", authors: 1},
		{path: "/list-templates", authors: 1},
		{path: "/list-templates/" + template.String(), authors: 1},
		{path: "/list-results", authors: 1},
		{path: "/list-results/" + result.String(), authors: 2},
		{path: "/list-results/" + result.String() + "/comments", authors: 1},
		{path: "/battles", authors: 1},
		{path: "/battles/" + battle.String(), authors: 1},
		{path: "/profiles/" + alice.String() + "/battles", authors: 1},
		{path: "/profiles/" + bob.String() + "/following", authors: 1},
		{path: "/profiles/" + bob.String() + "/followers", authors: 1},
		{path: "/profile/follow-requests", authors: 1},
		{path: "/profiles/" + alice.String(), authors: 1, noNameplate: true},
		{path: "/notifications", authors: 1, photoOnly: true},
	}
	avatar := image(512)
	avatarURL := "/storage/images/" + avatar + ".webp"
	own := func(rec *httptest.ResponseRecorder, photo string, custom bool) {
		t.Helper()
		var body map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if body["photoUrl"] != photo || body["hasCustomAvatar"] != custom {
			t.Errorf("own profile: photoUrl %v, hasCustomAvatar %v, want %s, %v", body["photoUrl"], body["hasCustomAvatar"], photo, custom)
		}
	}
	own(call("PUT", "/profile/avatar", "alice", `{"imageId":"`+avatar+`"}`, 200), avatarURL, true)
	for body, status := range map[string]int{
		`{"imageId":"` + image(513) + `"}`:       422,
		`{"imageId":"` + uuid.NewString() + `"}`: 422,
		`{"imageId":"x"}`:                        422,
		`{"imageId":"` + avatar + `","a":1}`:     400,
		`[]`:                                     400,
	} {
		call("PUT", "/profile/avatar", "alice", body, status)
	}
	if rec := call("PUT", "/profile/avatar", "bob", `{"imageId":"`+avatar+`"}`, 403); !strings.Contains(rec.Body.String(), "ULTIMATE_REQUIRED") {
		t.Errorf("without a subscription: %s", rec.Body.String())
	}
	call("PUT", "/profile/avatar", "nobody", `{}`, 401)
	call("DELETE", "/profile/avatar", "nobody", "", 401)
	check := func(stage string, active bool) {
		t.Helper()
		for _, tc := range cases {
			var body any
			rec := call("GET", tc.path, "bob", "", 200)
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			authors := authorObjects(body, alice.String())
			if len(authors) != tc.authors {
				t.Errorf("%s %s: %d author objects, want %d: %s", stage, tc.path, len(authors), tc.authors, rec.Body.String())
				continue
			}
			want := map[string]any{"avatarFrame": frame, "nameplate": nil, "badge": nil, "photoUrl": telegramPhoto}
			if tc.backdrop != "" {
				want["backdrop"] = tc.backdrop
			}
			if active {
				want["badge"] = badge
				want["photoUrl"] = avatarURL
				if !tc.noNameplate {
					want["nameplate"] = nameplate
				}
			}
			if tc.photoOnly {
				want = map[string]any{"photoUrl": want["photoUrl"]}
			}
			for _, a := range authors {
				if _, public := a["hasCustomAvatar"]; public {
					t.Errorf("%s %s: hasCustomAvatar is shown to others", stage, tc.path)
				}
				for key, value := range want {
					if a[key] != value {
						t.Errorf("%s %s: %s = %v, want %v", stage, tc.path, key, a[key], value)
					}
				}
			}
		}
	}
	check("active", true)
	exec(`UPDATE ultimate_payments SET expires_at = now() - interval '25 hours'`)
	check("expired", false)
	own(call("GET", "/profile", "alice", "", 200), telegramPhoto, true)
	exec(`UPDATE ultimate_payments SET expires_at = now() + interval '1 day'`)
	// A login brings the Telegram photo again, the avatar stays.
	if err := users.EnsureUser(ctx, userscontract.TelegramProfile{TelegramID: 1, FirstName: "User", Username: "alice", PhotoURL: telegramPhoto}); err != nil {
		t.Fatal(err)
	}
	check("renewed", true)
	exec(`UPDATE media_images SET removed_at = now() WHERE id = $1`, avatar)
	own(call("GET", "/profile", "alice", "", 200), telegramPhoto, false)
	exec(`UPDATE ultimate_payments SET expires_at = now() - interval '25 hours'`)
	own(call("DELETE", "/profile/avatar", "alice", "", 200), telegramPhoto, false)
	own(call("DELETE", "/profile/avatar", "alice", "", 200), telegramPhoto, false)

	// The HTTP contract of the shop and the wallet.
	var shop struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal(call("GET", "/shop/items", "bob", "", 200).Body.Bytes(), &shop); err != nil {
		t.Fatal(err)
	}
	ultimate := ""
	for _, item := range shop.Items {
		if item["ultimateOnly"] == true && item["kind"] == "nameplate" {
			ultimate = item["id"].(string)
		}
		if _, set := item["ultimateOnly"]; set && strings.HasPrefix(item["code"].(string), "complete_") {
			t.Errorf("ultimateOnly must be omitted when false: %v", item)
		}
	}
	if ultimate == "" {
		t.Fatal("no ultimate nameplate in the shop")
	}
	call("POST", "/shop/purchases", "alice", `{"itemId":"`+ultimate+`"}`, 404)
	call("PATCH", "/admin/shop-items/"+ultimate, "alice", `{"price":5}`, 422)
	call("PUT", "/gamification/equipped", "alice", `{"nameplate":"ultimate_emerald_nameplate"}`, 422)
	call("PUT", "/gamification/equipped", "alice", `{"badge":5}`, 422)
	exec(`UPDATE ultimate_payments SET expires_at = now() + interval '1 day'`)
	for _, rec := range []*httptest.ResponseRecorder{
		call("PUT", "/gamification/equipped", "alice", `{"nameplate":"ultimate_sapphire_nameplate","badge":"badge_book"}`, 200),
		call("GET", "/gamification/me", "alice", "", 200),
	} {
		for _, url := range []string{"ultimate_sapphire_nameplate.webp", "badge_book.webp", "frame_gold.webp"} {
			if !strings.Contains(rec.Body.String(), url) {
				t.Errorf("missing %s: %s", url, rec.Body.String())
			}
		}
	}
}
