package routes

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/labstack/echo/v4"

	authcontract "review-api/internal/modules/auth/contract"
	battlesmodule "review-api/internal/modules/battles"
	listsmodule "review-api/internal/modules/lists"
	notificationsmodule "review-api/internal/modules/notifications"
	reviewsmodule "review-api/internal/modules/reviews"
	usersmodule "review-api/internal/modules/users"
	userscontract "review-api/internal/modules/users/contract"
	"review-api/internal/platform/database"
	"review-api/internal/platform/eventbus"
	"review-api/internal/platform/httpserver"
)

type notificationsTestBot struct{ texts []string }

func (b *notificationsTestBot) SendMessage(_ context.Context, _ int64, text string, _ any) error {
	b.texts = append(b.texts, text)
	return nil
}

type inboxCard struct {
	ID     uuid.UUID `json:"id"`
	Type   string    `json:"type"`
	Title  string    `json:"title"`
	Body   string    `json:"body"`
	Count  int       `json:"count"`
	Actors []struct {
		ID       uuid.UUID `json:"id"`
		Name     string    `json:"name"`
		PhotoURL string    `json:"photoUrl"`
	} `json:"actors"`
	Subject  string     `json:"subject"`
	ActorID  *uuid.UUID `json:"actorId"`
	ReviewID *uuid.UUID `json:"reviewId"`
	ResultID *uuid.UUID `json:"resultId"`
	BattleID *uuid.UUID `json:"battleId"`
	IsRead   bool       `json:"isRead"`
}

func TestNotificationsIntegration(t *testing.T) {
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
	schema := "test_notifications_" + uuid.New().String()[:8]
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

	// Tokens are Telegram IDs: 1 is the author of everything, 2-6 are the others.
	auth := func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			id, err := strconv.ParseInt(strings.TrimPrefix(c.Request().Header.Get("Authorization"), "Bearer "), 10, 64)
			if err != nil {
				return echo.ErrUnauthorized
			}
			c.SetRequest(c.Request().WithContext(authcontract.WithIdentity(c.Request().Context(), authcontract.TelegramIdentity{TelegramID: id})))
			return next(c)
		}
	}
	users := usersmodule.New(usersmodule.Dependencies{Pool: pool, Auth: auth})
	var ids [7]uuid.UUID
	for i := 1; i < len(ids); i++ {
		if err := users.EnsureUser(ctx, userscontract.TelegramProfile{
			TelegramID: int64(i), FirstName: "User", Username: fmt.Sprintf("user%d", i), LanguageCode: "ru",
		}); err != nil {
			t.Fatal(err)
		}
		if ids[i], err = users.UserID(ctx, int64(i)); err != nil {
			t.Fatal(err)
		}
	}
	author := ids[1]
	exec(`UPDATE users SET photo_url = 'https://cdn.example/3.jpg' WHERE id = $1`, ids[3])

	bot := &notificationsTestBot{}
	reviews := reviewsmodule.New(reviewsmodule.Dependencies{Pool: pool, Auth: auth, Users: users})
	notifications := notificationsmodule.New(notificationsmodule.Dependencies{
		Pool: pool, Auth: auth, Users: users, Reviews: reviews, Bot: bot,
		Battles: battlesmodule.New(battlesmodule.Dependencies{Pool: pool}),
		Lists:   listsmodule.New(listsmodule.Dependencies{Pool: pool}),
	})
	dispatcher := eventbus.NewDispatcher()
	notifications.RegisterConsumers(dispatcher)
	e := echo.New()
	e.HTTPErrorHandler = httpserver.ErrorHandler
	SetupAPIRoutes(e, APIModules{Users: users, Reviews: reviews, Notifications: notifications}, APIOptions{})
	request := func(method, path string, user, status int) []byte {
		t.Helper()
		req := httptest.NewRequest(method, "/v1"+path, nil)
		req.Header.Set("Authorization", fmt.Sprintf("Bearer %d", user))
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		if rec.Code != status {
			t.Fatalf("%s %s: %d %s", method, path, rec.Code, rec.Body.String())
		}
		return rec.Body.Bytes()
	}
	inbox := func(user int) []inboxCard {
		t.Helper()
		var out struct {
			Items []inboxCard `json:"items"`
		}
		if err := json.Unmarshal(request("GET", "/notifications", user, 200), &out); err != nil {
			t.Fatal(err)
		}
		return out.Items
	}
	readAll := func() { t.Helper(); request("PATCH", "/notifications/read", 1, 204) }
	// Every event is delivered twice: a repeated delivery must change nothing.
	publish := func(event string, payload map[string]string) {
		t.Helper()
		raw, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		for range 2 {
			if err := dispatcher.Publish(ctx, event, raw); err != nil {
				t.Fatalf("%s: %v", event, err)
			}
		}
	}
	pushes := func(want ...string) {
		t.Helper()
		if strings.Join(bot.texts, "\n") != strings.Join(want, "\n") {
			t.Fatalf("pushes=%q want %q", bot.texts, want)
		}
		bot.texts = nil
	}

	movie, review := uuid.New(), uuid.New()
	exec(`INSERT INTO movies (id, title, info) VALUES ($1, 'Movie', '{"releaseStatus":"completed"}')`, movie)
	exec(`INSERT INTO reviews (id, author_id, reviewable_type, reviewable_id, title, rating, status) VALUES ($1, $2, 'movie', $3, 'Дюна', 8, 'published')`, review, author, movie)
	like := func(reviewID uuid.UUID, user int, isLike bool) {
		t.Helper()
		publish("review.voted", map[string]string{"reviewId": reviewID.String(), "userId": ids[user].String(), "isLike": strconv.FormatBool(isLike)})
	}

	t.Run("likes share a card and repeats are ignored", func(t *testing.T) {
		like(review, 1, true) // own like
		like(review, 2, true)
		like(review, 2, false)
		like(review, 2, true)
		like(review, 3, true)
		cards := inbox(1)
		if len(cards) != 1 {
			t.Fatalf("cards=%+v", cards)
		}
		c := cards[0]
		if c.Type != "like" || c.Count != 2 || c.Body != "@user3 и ещё 1 ставят лайк обзору «Дюна»" || c.Subject != "Дюна" ||
			c.ReviewID == nil || *c.ReviewID != review || c.ActorID == nil || *c.ActorID != ids[3] || c.IsRead {
			t.Fatalf("card=%+v", c)
		}
		if len(c.Actors) != 2 || c.Actors[0].ID != ids[3] || c.Actors[0].Name != "@user3" ||
			c.Actors[0].PhotoURL != "https://cdn.example/3.jpg" || c.Actors[1].ID != ids[2] {
			t.Fatalf("actors=%+v", c.Actors)
		}
		pushes("@user2 ставит лайк обзору «Дюна»")

		readAll()
		like(review, 2, true) // already counted, also after reading
		if cards = inbox(1); len(cards) != 1 || !cards[0].IsRead {
			t.Fatalf("cards=%+v", cards)
		}
		pushes()

		// New people open a new card, which must not show those of the read one.
		like(review, 4, true)
		like(review, 5, true)
		cards = inbox(1)
		if len(cards) != 2 || cards[0].Count != 2 || len(cards[0].Actors) != 2 ||
			cards[0].Actors[0].ID != ids[5] || cards[0].Actors[1].ID != ids[4] || cards[1].Count != 2 || cards[1].Actors[0].ID != ids[3] {
			t.Fatalf("cards=%+v", cards)
		}
		pushes("@user4 ставит лайк обзору «Дюна»")

		like(review, 6, true)
		if c := inbox(1)[0]; c.Count != 3 || len(c.Actors) != 3 {
			t.Fatalf("card=%+v", c)
		}
		pushes()
		readAll()
		like(uuid.New(), 2, true) // the review is gone: skipped, not an error
		pushes()
	})

	t.Run("follows and approvals", func(t *testing.T) {
		follow := map[string]string{"followerId": ids[2].String(), "followeeId": author.String()}
		publish("user.followed", follow)
		publish("user.followed", map[string]string{"followerId": ids[3].String(), "followeeId": author.String()})
		publish("user.followed", follow)
		if c := inbox(1)[0]; c.Type != "follow" || c.Count != 2 || c.Body != "@user3 и ещё 1 подписываются на вас" || c.Title != "Новые подписчики" {
			t.Fatalf("card=%+v", c)
		}
		pushes("@user2 подписывается на вас")
		before := len(inbox(1))
		publish("user.followed", map[string]string{
			"followerId": ids[4].String(), "followeeId": author.String(), "approved": "true", "notificationId": uuid.NewString(),
		})
		cards := inbox(4)
		if len(cards) != 1 || cards[0].Type != "follow_approved" || cards[0].Body != "@user1 принимает вашу заявку" || *cards[0].ActorID != author {
			t.Fatalf("requester cards=%+v", cards)
		}
		if len(inbox(1)) != before {
			t.Fatal("the owner was notified about their own approval")
		}
		pushes("@user1 принимает вашу заявку")
		readAll()
	})

	t.Run("battle votes are anonymous", func(t *testing.T) {
		battle := uuid.New()
		exec(`INSERT INTO battles (id, author_id, question, votes_count) VALUES ($1, $2, 'Кто сильнее?', 1)`, battle, author)
		vote := func(user int) {
			t.Helper()
			publish("battle.voted", map[string]string{"battleId": battle.String(), "authorId": author.String(), "userId": ids[user].String()})
		}
		vote(1) // the author's own vote
		vote(2)
		exec(`UPDATE battles SET votes_count = 3 WHERE id = $1`, battle)
		vote(3)
		c := inbox(1)[0]
		if c.Type != "battle_vote" || c.Count != 3 || c.Body != "В битве «Кто сильнее?» уже 3 голоса" || c.BattleID == nil || *c.BattleID != battle {
			t.Fatalf("card=%+v", c)
		}
		if raw := string(request("GET", "/notifications?limit=1", 1, 200)); len(c.Actors) != 0 || c.ActorID != nil ||
			strings.Contains(raw, ids[2].String()) || strings.Contains(raw, ids[3].String()) || !strings.Contains(raw, `"actors":[]`) {
			t.Fatalf("voters are exposed: %s", raw)
		}
		pushes("В битве «Кто сильнее?» первый голос")
		readAll()
		exec(`UPDATE battles SET deleted_at = NOW() WHERE id = $1`, battle)
		vote(4)
		if !inbox(1)[0].IsRead {
			t.Fatal("notified about a deleted battle")
		}
		pushes()
	})

	t.Run("top likes", func(t *testing.T) {
		template, version, result := uuid.New(), uuid.New(), uuid.New()
		exec(`INSERT INTO list_templates (id, author_id, type_code, title) VALUES ($1, $2, 'movie', 'T')`, template, author)
		exec(`INSERT INTO list_template_versions (id, template_id, revision, author_id, type_code, format, title) VALUES ($1, $2, 1, $3, 'movie', 'tiers', 'T')`, version, template, author)
		exec(`INSERT INTO list_results (id, author_id, template_id, version_id, title, status, first_published_at) VALUES ($1, $2, $3, $4, 'Мой топ', 'published', NOW())`, result, author, template, version)
		vote := func(user int, isLike string) {
			t.Helper()
			publish("list_result.voted", map[string]string{"resultId": result.String(), "authorId": author.String(), "userId": ids[user].String(), "isLike": isLike})
		}
		vote(2, "false")
		vote(3, "true")
		c := inbox(1)[0]
		if c.Type != "list_like" || c.Count != 1 || c.Body != "@user3 ставит лайк топу «Мой топ»" || c.ResultID == nil || *c.ResultID != result || len(c.Actors) != 1 {
			t.Fatalf("card=%+v", c)
		}
		pushes("@user3 ставит лайк топу «Мой топ»")
		readAll()
		exec(`UPDATE list_results SET moderation_hidden_at = NOW() WHERE id = $1`, result)
		vote(4, "true")
		if !inbox(1)[0].IsRead {
			t.Fatal("notified about a hidden top")
		}
		pushes()
	})

	t.Run("achievements share a card", func(t *testing.T) {
		first, second, third := uuid.NewString(), uuid.NewString(), uuid.NewString()
		unlock := func(id, title string) {
			t.Helper()
			publish("unlock.granted", map[string]string{"userId": author.String(), "achievementId": id, "code": "c", "title": title})
		}
		unlock(first, "First review")
		unlock(second, "Movie critic")
		unlock(first, "First review")
		c := inbox(1)[0]
		if c.Type != "achievement" || c.Count != 2 || c.Body != "Получено достижение «Movie critic» и ещё 1" || c.Subject != "Movie critic" ||
			len(c.Actors) != 0 || c.ActorID != nil || c.IsRead {
			t.Fatalf("card=%+v", c)
		}
		pushes("Получено достижение «First review»")
		readAll()

		unlock(second, "Movie critic") // already announced, also after reading
		if !inbox(1)[0].IsRead {
			t.Fatal("the same achievement was announced again")
		}
		pushes()

		unlock(third, "") // published by the version before titles
		if c := inbox(1)[0]; c.Count != 1 || c.Body != "Получено новое достижение" || c.Subject != "" {
			t.Fatalf("card=%+v", c)
		}
		pushes("Получено новое достижение")

		// The same achievement of another person is separate news.
		publish("unlock.granted", map[string]string{"userId": ids[2].String(), "achievementId": first, "title": "First review"})
		if cards := inbox(2); len(cards) != 1 || cards[0].Count != 1 {
			t.Fatalf("cards=%+v", cards)
		}
		pushes("Получено достижение «First review»")
		readAll()
	})

	t.Run("every type has a switch", func(t *testing.T) {
		req := httptest.NewRequest("PATCH", "/v1/notification-settings", strings.NewReader(
			`{"items":[{"name":"battle_vote","enabled":false},{"name":"list_like","enabled":false},{"name":"follow_approved","enabled":false},{"name":"achievement","enabled":false}]}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer 1")
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		var out struct {
			Items []struct {
				Name    string `json:"name"`
				Title   string `json:"title"`
				Text    string `json:"text"`
				Enabled bool   `json:"enabled"`
			} `json:"items"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || len(out.Items) != 9 {
			t.Fatalf("%d %s %v", rec.Code, rec.Body.String(), err)
		}
		for _, item := range out.Items {
			off := item.Name == "battle_vote" || item.Name == "list_like" || item.Name == "follow_approved" || item.Name == "achievement"
			if item.Enabled == off || len(item.Title) < 2 || len(item.Text) < 2 {
				t.Errorf("item=%+v", item)
			}
		}
		before := len(inbox(1))
		publish("unlock.granted", map[string]string{"userId": author.String(), "achievementId": uuid.NewString(), "title": "Muted"})
		if len(inbox(1)) != before {
			t.Fatal("notified about a muted type")
		}
		pushes()
	})

	t.Run("cards from before the migration", func(t *testing.T) {
		if err := database.MigrateDownTo(ctx, pool, 53); err != nil {
			t.Fatal(err)
		}
		exec(`DELETE FROM notifications`)
		old := func(kind string, actor uuid.UUID, reviewID any, read bool) {
			t.Helper()
			exec(`INSERT INTO notifications (id, user_id, type_name, title, body, actor_id, review_id, read_at)
				VALUES ($1, $2, $3, 'Старое', 'Старый текст', $4, $5, CASE WHEN $6 THEN NOW() END)`, uuid.New(), author, kind, actor, reviewID, read)
		}
		old("like", ids[2], review, false)
		old("like", ids[2], review, false) // the old bug: the same like twice
		old("like", ids[3], uuid.New(), true)
		old("follow", ids[2], nil, true)
		if err := database.MigrateUp(ctx, pool); err != nil {
			t.Fatal(err)
		}
		bodies := map[string]int{}
		for _, c := range inbox(1) {
			bodies[c.Body]++
			if c.Count != 1 || len(c.Actors) != 1 {
				t.Errorf("card=%+v", c)
			}
		}
		if len(bodies) != 3 || bodies["@user2 ставит лайк обзору «Дюна»"] != 2 ||
			bodies["@user3 ставит лайк вашему обзору"] != 1 || bodies["@user2 подписывается на вас"] != 1 {
			t.Fatalf("bodies=%v", bodies)
		}
		like(review, 2, true)
		if len(inbox(1)) != 4 {
			t.Fatal("a like from before the migration notified again")
		}
		pushes()
	})
}
