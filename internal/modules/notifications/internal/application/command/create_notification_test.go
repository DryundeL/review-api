package command

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"

	"review-api/internal/modules/notifications/internal/application/ports"
	"review-api/internal/modules/notifications/internal/domain"
	userscontract "review-api/internal/modules/users/contract"
	"review-api/internal/platform/i18n"
)

type createFake struct {
	*fakePrefs
	locale i18n.Locale
	allow  bool
	// joins makes Save report that the event joined an unread card.
	joins     bool
	saved     []ports.Notification
	grouping  ports.Grouping
	botTexts  []string
	botMarkup any
}

func newCreateFake() *createFake {
	return &createFake{fakePrefs: newFakePrefs(), locale: i18n.RU, allow: true}
}

func (f *createFake) Save(_ context.Context, item ports.Notification, group ports.Grouping) (bool, error) {
	f.saved = append(f.saved, item)
	f.grouping = group
	return !f.joins, nil
}
func (f *createFake) ListInbox(context.Context, uuid.UUID, int, int) ([]ports.Notification, error) {
	return nil, nil
}
func (f *createFake) UnreadCount(context.Context, uuid.UUID) (int64, error) { return 0, nil }
func (f *createFake) MarkRead(context.Context, uuid.UUID, uuid.UUID) error  { return nil }
func (f *createFake) MarkAllRead(context.Context, uuid.UUID) error          { return nil }

func (f *createFake) UserRef(_ context.Context, id uuid.UUID) (userscontract.UserRef, error) {
	return userscontract.UserRef{ID: id, TelegramID: 99, Username: "ann", FirstName: "Ann"}, nil
}

func (f *createFake) AllowNotificationsByUserID(context.Context, uuid.UUID) (bool, error) {
	return f.allow, nil
}

func (f *createFake) LocaleByUserID(context.Context, uuid.UUID) (i18n.Locale, error) {
	return f.locale, nil
}

func (f *createFake) SendMessage(_ context.Context, _ int64, text string, markup any) error {
	f.botTexts = append(f.botTexts, text)
	f.botMarkup = markup
	return nil
}

func (f *createFake) handle(t *testing.T, miniAppURL string, in CreateInput) {
	t.Helper()
	h := NewCreateNotificationHandler(f, f, f, f, f, NewLinks(miniAppURL), nil)
	if err := h.Handle(context.Background(), in); err != nil {
		t.Fatal(err)
	}
}

func likeInput() CreateInput {
	review := uuid.New()
	return CreateInput{RecipientID: uuid.New(), ActorID: uuid.New(), TypeName: domain.TypeLike, ReviewID: &review, Subject: "X"}
}

func TestCreateDelivery(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		setup        func(*createFake)
		saved, calls int
	}{
		"new card":                {func(*createFake) {}, 1, 1},
		"disabled type":           {func(f *createFake) { f.enabled[domain.TypeLike] = false }, 0, 0},
		"bot turned off":          {func(f *createFake) { f.allow = false }, 1, 0},
		"joined card stays quiet": {func(f *createFake) { f.joins = true }, 1, 0},
	} {
		f := newCreateFake()
		tc.setup(f)
		f.handle(t, "", likeInput())
		if len(f.saved) != tc.saved || len(f.botTexts) != tc.calls {
			t.Errorf("%s: saved=%d bot=%d", name, len(f.saved), len(f.botTexts))
		}
	}
	f := newCreateFake()
	own := likeInput()
	own.ActorID = own.RecipientID
	f.handle(t, "", own)
	if len(f.saved) != 0 {
		t.Error("notified about one's own action")
	}
}

func TestCreatePushUsesRecipientLocale(t *testing.T) {
	t.Parallel()
	for locale, want := range map[i18n.Locale][2]string{
		i18n.EN: {"@ann liked your review “X”", "Open"},
		i18n.RU: {"@ann ставит лайк обзору «X»", "Открыть"},
	} {
		f := newCreateFake()
		f.locale = locale
		f.handle(t, "https://app.example", likeInput())
		markup, _ := f.botMarkup.(inlineKeyboard)
		if len(f.botTexts) != 1 || f.botTexts[0] != want[0] || len(markup.Rows) != 1 || markup.Rows[0][0].Text != want[1] {
			t.Errorf("%s: %q %+v", locale, f.botTexts, f.botMarkup)
		}
	}
}

func TestCreateKeepsCommentTextOutOfPush(t *testing.T) {
	t.Parallel()
	f := newCreateFake()
	review, comment := uuid.New(), uuid.New()
	f.handle(t, "", CreateInput{
		RecipientID: uuid.New(), ActorID: uuid.New(), TypeName: domain.TypeComment,
		ReviewID: &review, CommentID: &comment, Subject: "X", Comment: "Финал ||все умрут||",
	})
	if f.saved[0].Excerpt != "Финал ▒▒▒" || f.botTexts[0] != "@ann комментирует обзор «X»" || f.grouping.Key != "" {
		t.Fatalf("saved=%+v push=%q", f.saved[0], f.botTexts)
	}
}

func TestCreateBattleVoteIsAnonymous(t *testing.T) {
	t.Parallel()
	f := newCreateFake()
	battle, voter := uuid.New(), uuid.New()
	f.handle(t, "", CreateInput{
		RecipientID: uuid.New(), ActorID: voter, TypeName: domain.TypeBattleVote, BattleID: &battle, Subject: "Кто?", Votes: 12,
	})
	if f.saved[0].ActorID != nil || f.saved[0].Total != 12 || f.botTexts[0] != "В битве «Кто?» уже 12 голосов" {
		t.Fatalf("saved=%+v push=%q", f.saved[0], f.botTexts)
	}
	want := ports.Grouping{Key: "battle_vote:" + battle.String(), ActorID: voter, OncePerActor: true}
	if f.grouping != want {
		t.Fatalf("grouping=%+v", f.grouping)
	}
}

func TestCreateAchievementHasNoActor(t *testing.T) {
	t.Parallel()
	f := newCreateFake()
	user, achievement := uuid.New(), uuid.New()
	f.handle(t, "", CreateInput{RecipientID: user, TypeName: domain.TypeAchievement, AchievementID: &achievement, Subject: "First review"})
	if len(f.saved) != 1 || f.saved[0].ActorID != nil || f.saved[0].Total != 1 ||
		len(f.botTexts) != 1 || f.botTexts[0] != "Получено достижение «First review»" {
		t.Fatalf("saved=%+v push=%q", f.saved, f.botTexts)
	}
	want := ports.Grouping{
		Key: "achievement", OnceKey: "achievement:" + achievement.String(), ActorID: user, OncePerActor: true, CountActors: true,
	}
	if f.grouping != want {
		t.Fatalf("grouping=%+v", f.grouping)
	}
	// Other types still need a person, and an achievement needs its ID.
	f = newCreateFake()
	f.handle(t, "", CreateInput{RecipientID: user, TypeName: domain.TypeFollow})
	f.handle(t, "", CreateInput{RecipientID: user, TypeName: domain.TypeAchievement})
	if len(f.saved) != 0 {
		t.Fatalf("saved=%+v", f.saved)
	}
}

func TestPushButtonOpensThePage(t *testing.T) {
	t.Parallel()
	id, comment, parent := uuid.New(), uuid.New(), uuid.New()
	s := id.String()
	for want, item := range map[string]ports.Notification{
		"/reviews/" + s: {TypeName: domain.TypeLike, ReviewID: &id, ActorID: &parent},
		"/reviews/" + s + "?commentId=" + comment.String():                                         {TypeName: domain.TypeComment, ReviewID: &id, CommentID: &comment},
		"/reviews/" + s + "?commentId=" + comment.String() + "&parentCommentId=" + parent.String(): {TypeName: domain.TypeCommentReply, ReviewID: &id, CommentID: &comment, ParentCommentID: &parent},
		"/list-results/" + s:    {TypeName: domain.TypeListLike, ResultID: &id, ActorID: &parent},
		"/battles/" + s:         {TypeName: domain.TypeBattleVote, BattleID: &id},
		"/profiles/" + s:        {TypeName: domain.TypeFollow, ActorID: &id},
		"/profile?tab=requests": {TypeName: domain.TypeFollowRequest, ActorID: &id},
		"/achievements":         {TypeName: domain.TypeAchievement},
	} {
		// The app may live under a path, with or without a trailing slash.
		for _, base := range []string{"https://app.example", "https://app.example/sub/"} {
			raw, err := json.Marshal(NewLinks(base).markup(i18n.RU, item))
			if err != nil {
				t.Fatal(err)
			}
			var got inlineKeyboard
			if err := json.Unmarshal(raw, &got); err != nil {
				t.Fatal(err)
			}
			if url := got.Rows[0][0].WebApp.URL; url != strings.TrimSuffix(base, "/")+want {
				t.Errorf("url=%s want %s", url, want)
			}
		}
	}
	for _, base := range []string{"", "http://app.example", "https://", "https://u:p@app.example", "://", "app.example"} {
		if markup := NewLinks(base).markup(i18n.RU, ports.Notification{}); markup != nil {
			t.Errorf("%q made a button: %v", base, markup)
		}
	}
}
