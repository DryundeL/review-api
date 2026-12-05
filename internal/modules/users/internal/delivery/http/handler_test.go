package usershttp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"

	authcontract "review-api/internal/modules/auth/contract"
	"review-api/internal/modules/users/contract"
	"review-api/internal/modules/users/internal/application/ports"
	"review-api/internal/modules/users/internal/application/query"
	"review-api/internal/modules/users/internal/domain"
	"review-api/internal/platform/httpserver"
)

type stubProfiles struct {
	needsOnboarding bool
	private         bool
	user            domain.User
	followers       int64
	following       int64
	isFollowing     bool
}

func (s stubProfiles) FindByTelegramID(context.Context, int64) (domain.User, error) {
	return s.user, nil
}

func (s stubProfiles) FindByID(_ context.Context, userID uuid.UUID) (domain.User, error) {
	if userID != s.user.ID {
		return domain.User{}, contract.ErrNotFound
	}
	return s.user, nil
}

func (s stubProfiles) FindCardByID(_ context.Context, userID, viewerID uuid.UUID) (ports.ProfileCard, error) {
	if userID != s.user.ID {
		return ports.ProfileCard{}, contract.ErrNotFound
	}
	following := s.isFollowing && viewerID != uuid.Nil && viewerID != s.user.ID
	return ports.ProfileCard{
		NeedsOnboarding: s.needsOnboarding, IsProfilePrivate: s.private, User: s.user, FollowersCount: s.followers, FollowingCount: s.following, IsFollowing: following,
	}, nil
}

func (s stubProfiles) FindCardByTelegramID(_ context.Context, telegramID int64, _ uuid.UUID) (ports.ProfileCard, error) {
	if telegramID != s.user.TelegramID {
		return ports.ProfileCard{}, contract.ErrNotFound
	}
	return ports.ProfileCard{NeedsOnboarding: s.needsOnboarding, IsProfilePrivate: s.private, User: s.user, FollowersCount: s.followers, FollowingCount: s.following}, nil
}

type stubUsers struct {
	id uuid.UUID
}

func (s stubUsers) UserID(context.Context, int64) (uuid.UUID, error) {
	return s.id, nil
}

func TestProfile(t *testing.T) {
	t.Parallel()
	uid := uuid.MustParse("11111111-1111-1111-1111-111111111111")
	h := NewHandler(query.NewGetProfileHandler(stubProfiles{
		user: domain.User{
			ID: uid, TelegramID: 42, Username: "ann", FirstName: "Ann",
			PhotoURL: "https://t.me/i/userpic/320/ann.jpg", Email: "ann@example.com",
		},
		followers: 3, following: 1, needsOnboarding: true,
	}), nil, nil, stubUsers{id: uid}, nil)
	e := echo.New()
	e.HTTPErrorHandler = httpserver.ErrorHandler
	e.GET("/v1/profile", h.Profile, func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			ctx := authcontract.WithIdentity(c.Request().Context(), authcontract.TelegramIdentity{TelegramID: 42})
			c.SetRequest(c.Request().WithContext(ctx))
			return next(c)
		}
	})

	req := httptest.NewRequest(http.MethodGet, "/v1/profile", nil)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d body %s", rec.Code, rec.Body.String())
	}
	var body profileResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.NeedsOnboarding == nil || !*body.NeedsOnboarding {
		t.Fatalf("needsOnboarding = %v", body.NeedsOnboarding)
	}
	if !body.IsMe || body.FollowersCount != 3 || body.FollowingCount != 1 || body.TelegramID == nil || *body.TelegramID != 42 {
		t.Fatalf("body = %+v", body)
	}
	if body.PhotoURL != "https://t.me/i/userpic/320/ann.jpg" {
		t.Fatalf("photoUrl = %q", body.PhotoURL)
	}
	if body.Email != "ann@example.com" {
		t.Fatalf("email = %q", body.Email)
	}
}

func TestPublicProfile_isMeAndIsFollowing(t *testing.T) {
	t.Parallel()
	target := uuid.MustParse("11111111-1111-1111-1111-111111111111")
	viewer := uuid.MustParse("22222222-2222-2222-2222-222222222222")
	h := NewHandler(query.NewGetProfileHandler(stubProfiles{
		user:      domain.User{ID: target, TelegramID: 42, Username: "ann", FirstName: "Ann", Email: "ann@example.com"},
		followers: 2, isFollowing: true,
	}), nil, nil, stubUsers{id: viewer}, nil)
	e := echo.New()
	e.HTTPErrorHandler = httpserver.ErrorHandler
	e.GET("/v1/profiles/:id", h.PublicProfile, func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			ctx := authcontract.WithIdentity(c.Request().Context(), authcontract.TelegramIdentity{TelegramID: 99})
			c.SetRequest(c.Request().WithContext(ctx))
			return next(c)
		}
	})

	req := httptest.NewRequest(http.MethodGet, "/v1/profiles/"+target.String(), nil)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d body %s", rec.Code, rec.Body.String())
	}
	var body profileResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.IsMe || !body.IsFollowing || body.FollowersCount != 2 || body.TelegramID != nil || body.Email != "" {
		t.Fatalf("other body = %+v", body)
	}

	// own id via /profiles/{id}
	h = NewHandler(query.NewGetProfileHandler(stubProfiles{
		user:      domain.User{ID: viewer, TelegramID: 99, Username: "bob", FirstName: "Bob"},
		followers: 0,
	}), nil, nil, stubUsers{id: viewer}, nil)
	e = echo.New()
	e.HTTPErrorHandler = httpserver.ErrorHandler
	e.GET("/v1/profiles/:id", h.PublicProfile, func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			ctx := authcontract.WithIdentity(c.Request().Context(), authcontract.TelegramIdentity{TelegramID: 99})
			c.SetRequest(c.Request().WithContext(ctx))
			return next(c)
		}
	})
	req = httptest.NewRequest(http.MethodGet, "/v1/profiles/"+viewer.String(), nil)
	rec = httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if !body.IsMe || body.IsFollowing || body.TelegramID == nil {
		t.Fatalf("self via id body = %+v", body)
	}
}

func TestPrivacySettingsJSON(t *testing.T) {
	for _, private := range []bool{true, false} {
		raw, err := json.Marshal(settingsJSON(domain.Settings{Language: "ru", AllowNotifications: true, IsProfilePrivate: private}))
		if err != nil {
			t.Fatal(err)
		}
		var got map[string]any
		if err := json.Unmarshal(raw, &got); err != nil {
			t.Fatal(err)
		}
		if value, ok := got["isProfilePrivate"]; !ok || value != private {
			t.Fatalf("settings=%s", raw)
		}
	}
}

func TestSettingsJSONTheme(t *testing.T) {
	raw, err := json.Marshal(settingsJSON(domain.Settings{Language: "ru", Theme: domain.ThemeDark}))
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if got["theme"] != "dark" {
		t.Fatalf("settings=%s", raw)
	}
}

func TestPrivateProfileAccess(t *testing.T) {
	owner := uuid.New()
	for _, tc := range []struct {
		name                        string
		private, own, authenticated bool
		status                      int
	}{
		{"public anonymous", false, false, false, 200}, {"private anonymous", true, false, false, 404},
		{"private other", true, false, true, 404}, {"private owner", true, true, true, 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			viewer := uuid.New()
			if tc.own {
				viewer = owner
			}
			h := NewHandler(query.NewGetProfileHandler(stubProfiles{user: domain.User{ID: owner, TelegramID: 42, FirstName: "Owner"}, private: tc.private}), nil, nil, stubUsers{id: viewer}, nil)
			auth := func(next echo.HandlerFunc) echo.HandlerFunc {
				return func(c echo.Context) error {
					ctx := authcontract.WithIdentity(c.Request().Context(), authcontract.TelegramIdentity{TelegramID: 42})
					c.SetRequest(c.Request().WithContext(ctx))
					return next(c)
				}
			}
			for _, suffix := range []string{"", "/reviews", "/following", "/followers", "/achievements"} {
				e := echo.New()
				e.HTTPErrorHandler = httpserver.ErrorHandler
				if suffix == "" {
					e.GET("/profiles/:id", h.PublicProfile, optionalAuth(auth))
				} else {
					e.GET("/profiles/:id"+suffix, func(c echo.Context) error { return c.NoContent(200) }, optionalAuth(auth), h.ProfileAccess)
				}
				req := httptest.NewRequest(http.MethodGet, "/profiles/"+owner.String()+suffix, nil)
				if tc.authenticated {
					req.Header.Set("Authorization", "Bearer test")
				}
				rec := httptest.NewRecorder()
				e.ServeHTTP(rec, req)
				if rec.Code != tc.status {
					t.Fatalf("suffix=%s status=%d body=%s", suffix, rec.Code, rec.Body.String())
				}
				if rec.Header().Get("Cache-Control") != "no-store" {
					t.Fatalf("cacheable private resource %s", suffix)
				}
			}
		})
	}
}

func TestProfileOnboardingVisibility(t *testing.T) {
	for _, needs := range []bool{true, false} {
		for _, own := range []bool{true, false} {
			h := &Handler{}
			out := h.profileJSON(context.Background(), query.Card{NeedsOnboarding: needs}, own)
			data, err := json.Marshal(out)
			if err != nil {
				t.Fatal(err)
			}
			var body map[string]any
			if err := json.Unmarshal(data, &body); err != nil {
				t.Fatal(err)
			}
			value, present := body["needsOnboarding"]
			if present != own || (own && value != needs) {
				t.Fatalf("own=%v needs=%v body=%s", own, needs, data)
			}
		}
	}
}
