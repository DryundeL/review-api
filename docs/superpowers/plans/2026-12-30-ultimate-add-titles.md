# review-hub ultimate, Stage 4 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A subscriber pastes a link to a known site, sees the title read from an open source, and adds it to the common catalog at once.

**Architecture:** A pure domain function turns a link into "site + number"; the address itself is never opened. One package per outside world (`infrastructure/sources`) turns a site and a number into the existing `domain.Draft`, which passes the same validation as an import. One command looks up, one adds; the draft waits between them in Redis. The app has one feature used in four places.

**Tech Stack:** Go, Echo v4, pgx v5, Goose, go-redis; React 19, react-query, zod in `review-app`. No new dependencies.

**Spec:** `docs/superpowers/specs/2026-12-30-ultimate-add-titles-design.md`

## Global Constraints

- Subscribers only, for a look-up too. 10 added titles in any 24 hours, 30 look-ups an hour per person; opening an existing title does not count towards the 10.
- The server never opens the address a person sent. Hosts of outgoing requests are constants. Redirects are not followed.
- One request 6 seconds, a whole look-up 12, an answer 4 MB. One request at a time to Wikimedia.
- The client sends only `{url}`; nothing else it says about a title is used.
- Refusals: 422 `VALIDATION_ERROR`, field `url`, reason `ultimate_required`, `unsupported_site`, `not_a_title`, `not_found`, `unsupported_kind`, `use_shikimori` or `adult`; 429 `RATE_LIMITED` (look-ups) or `TITLES_LIMIT` (added titles); 503 `SOURCE_UNAVAILABLE`.
- The end of a subscription never removes or hides an added title.
- `User-Agent: review-hub-bot/1.0 (+<MINI_APP_URL>)`, without an email. The address part is left out when the setting is empty.
- Tests never use the network: saved real answers in `testdata/`, served by `httptest`.
- Code, comments and commits in English; UI and bot texts in Russian and English through `tr(ru, en)`.
- Branch `ultimate-stage-4` in both repositories (`review-app`: create it from `origin/main`); one commit per task, in the order of this plan. Nothing is pushed without the owner's word: a push to `main` deploys.
- Do not touch the deleted `docs/frontend-*.md` (review-api) and the untracked `.claude/` (review-app). Stage files by path.
- Integration tests: `set -a && . ./.env && set +a && TEST_DATABASE_URL="postgres://${DB_USER}:${DB_PASSWORD}@localhost:5432/review_test?sslmode=disable" go test -race ./<package>`. Never print `.env`.
- Frontend checks: `npm test`, `npm run test:ssr`, `npm run lint`, `npm run build`, run in parallel (the build before `test:ssr`). Page tests wait for an event, never for a fixed pause.

**Refinements of the spec**, found while planning; the spec is corrected:

1. **Time.** The HTTP server cuts every answer after 15 seconds, so a look-up has 12 seconds, not 20.
2. **Wikidata** is asked through its query service: one request finds the item by a number (0.4-2 s), one reads everything (0.4-2.4 s). Searching and reading in a single request ran into the time limit.
3. **A Wikipedia link** is resolved by Wikipedia itself, which follows renamed articles; so an article name never gets into a Wikidata query.
4. **Genres** need no list of numbers: the English label of a Wikidata genre contains the word ("drama television series"). Checked on the 45 most common genres of 500 titles of the catalog.
5. **New reason `use_shikimori`** for anime and manga that Wikidata knows without a MyAnimeList number.

## Review Focus

1. A link with something hostile: `https://imdb.com@evil.example/title/tt1`, `https://imdb.com.evil.example/…`, `https://evil.example/imdb.com/title/tt1`, a number with a quote or a brace → refused before any request (Task 1).
2. A source answers with HTML, half of a JSON, 5 MB, a 302, or nothing at all → 503 within 12 seconds, nothing is saved or cached (Tasks 2, 3).
3. Two quick presses of "Add", or two people at once → one row, both see the title (Task 4).
4. The form behind the window: adding a title in a half-written tier list or battle does not lose the form (Task 7).
5. A title without a year, a cover, a Russian name or a description → it is added and its page opens (Tasks 3, 4).

## Files

| Path | Responsibility |
|---|---|
| `internal/modules/catalog/internal/domain/source_link.go` | link → site and number |
| `internal/modules/catalog/internal/infrastructure/sources/` | site and number → draft; `client.go`, `shikimori.go`, `steam.go`, `openlibrary.go`, `wikidata.go`, `genres.go` |
| `internal/modules/catalog/internal/application/command/add_by_link.go` | subscription, limits, cache, saving |
| `internal/modules/catalog/internal/application/{query/added.go,command/delete_added.go}` | the owner's list and removal |
| `migrations/00058_battle_options_unlink.sql` | a removed title leaves no dead link in a battle |
| `review-app/src/features/add-title/` | the window for all four places |

---

## Release part 1: the server (review-api)

### Task 1: Reading a link

**Files:**
- Create: `internal/modules/catalog/internal/domain/{source_link.go,source_link_test.go}`
- Modify: `internal/modules/catalog/contract/errors.go`

**Interfaces:**
- Produces: `contract.FieldError` gets `Reason string` (empty for the import, whose answers do not change); constants `ReasonUltimateRequired`, `ReasonUnsupportedSite`, `ReasonNotATitle`, `ReasonNotFound`, `ReasonUnsupportedKind`, `ReasonUseShikimori`, `ReasonAdult`; `contract.ErrSourceUnavailable`, `contract.ErrTitlesLimit`, `contract.ErrRateLimited`
- Produces: `type SourceLink struct { Site Site; ID string }`; `ParseSourceLink(raw string) (SourceLink, error)`; `Site` constants `SiteMALAnime`, `SiteMALManga`, `SiteIMDb`, `SiteKinopoisk`, `SiteTMDBMovie`, `SiteTMDBTV`, `SiteWikipediaRU`, `SiteWikipediaEN`, `SiteWikidata`, `SiteOpenLibraryWork`, `SiteOpenLibraryBook`, `SiteSteam`

- [ ] **Step 1: Failing table test** `TestParseSourceLink`:

```go
{"https://shikimori.io/animes/z5114-fullmetal-alchemist-brotherhood", SiteMALAnime, "5114"},
{"https://shikimori.one/ranobe/9115-ookami-to-koushinryou", SiteMALManga, "9115"},
{"https://shikimori.me/mangas/y2-berserk?x=1#top", SiteMALManga, "2"},
{"https://myanimelist.net/manga/121496/Solo_Leveling", SiteMALManga, "121496"},
{"https://m.imdb.com/ru/title/tt0133093/?ref_=x", SiteIMDb, "tt0133093"},
{"https://www.kinopoisk.ru/series/464963/", SiteKinopoisk, "464963"},
{"https://www.themoviedb.org/movie/603-the-matrix", SiteTMDBMovie, "603"},
{"https://www.themoviedb.org/tv/1396", SiteTMDBTV, "1396"},
{"https://ru.m.wikipedia.org/wiki/%D0%91%D1%80%D0%B0%D1%82", SiteWikipediaRU, "Брат"},
{"https://www.wikidata.org/wiki/Q83495", SiteWikidata, "Q83495"},
{"https://openlibrary.org/works/OL45804W/Fantastic_Mr_Fox", SiteOpenLibraryWork, "OL45804W"},
{"https://openlibrary.org/books/OL7353617M", SiteOpenLibraryBook, "OL7353617M"},
{"https://store.steampowered.com/app/620/Portal_2/", SiteSteam, "620"},
// unsupported_site: another host, http, a port, a login, an IP, "imdb.com.evil.example",
//   "https://imdb.com@evil.example/title/tt0133093", "https://evil.example/imdb.com/title/tt0133093", de.wikipedia.org
// not_a_title: imdb.com/name/nm0000206, imdb.com/title/tt1%22%7D, themoviedb.org/person/1, openlibrary.org/authors/OL1A,
//   ru.wikipedia.org/wiki/Служебная:Поиск, store.steampowered.com/bundle/232, an article name over 255 bytes or with a line break
// unsupported_site: "", 2049 characters, "не ссылка"
```

- [ ] **Step 2: Run** `go test ./internal/modules/catalog/...`. Expected: FAIL, undefined `ParseSourceLink`.
- [ ] **Step 3: Implement** with the existing `parsePublicHTTPS`, a map "exact host → list of anchored patterns" and `www.`/`m.` variants listed as own hosts. Numbers have at most 10 digits. Wikipedia: the decoded path after `/wiki/`, `_` → space, refused when the part before `:` is a service namespace (`Служебная`, `Special`, `Файл`, `File`, `Категория`, `Category`, `Участник`, `User`, `Обсуждение`, `Talk`, `Шаблон`, `Template`).
- [ ] **Step 4: Run** the same command. Expected: PASS, import tests unchanged.
- [ ] **Step 5: Commit** `feat(catalog): recognise links to the sources of titles`

### Task 2: Shikimori, Steam and Open Library

**Files:**
- Create: `internal/modules/catalog/internal/infrastructure/sources/{client.go,sources.go,shikimori.go,steam.go,openlibrary.go,genres.go,sources_test.go,testdata/*.json}`

**Interfaces:**
- Consumes: `domain.SourceLink`, `domain.Draft`, `domain.Info`
- Produces: `New(siteURL string) *Sources`; `(*Sources) Fetch(ctx context.Context, link domain.SourceLink) (domain.Draft, error)`; `genresOf(labels []string, game bool) []string`; base addresses are fields that tests replace

- [ ] **Step 1: Save real answers** once by hand (`curl`, one request each, shortened texts) into `testdata/`: Shikimori anime 5114 and 199, manga 121496, light novel 9115, an `rx` title, a `music` title; Steam 620, DLC 2778580, adult 1126320; Open Library work, edition and author of `OL45804W`.
- [ ] **Step 2: Failing tests**, drafts compared field by field and passed through `domain.NewImported`:
  - 5114 → `anime_series`, source `mal_anime`, id `5114`, title "Стальной алхимик: Братство", original "Fullmetal Alchemist: Brotherhood", links `shikimori` and `mal`, no `[anime=` and no `[[` in the description; 199 → `anime_movie`; 121496 → `manhwa`, country `KR`; 9115 → `light_novel`.
  - `rx` or `isCensored` → `adult`; `music`, `pv`, `cm`, `doujin` → `unsupported_kind`; an empty list → `not_found`.
  - 620 → `game`, source `steam`, title "Portal 2", Russian and English descriptions, developers, `releaseDate` "2011-04-19", poster on `shared.akamai.steamstatic.com`; 2778580 (`type` 4) → `unsupported_kind`; 1126320 (descriptor 3) → `adult`; `success` not 1 → `not_found`.
  - `OL7353617M` → its work `OL45804W`; author names; the first positive cover; a redirect answer is followed once, a second one is `not_found`.
  - `genresOf`: `["Award Winning"]` → none; `["Combat Sports"]` → `sports`; `["Boys Love"]` → `lgbtq`; `["Ecchi"]` → `erotic`; `["Strategy Game"]` → none for anime.
  - `client`: 302, 404, 429, 500, HTML, half a JSON, 4 MB + 1 byte, a server that is silent for longer than the limit → `ErrSourceUnavailable` (404 → `not_found`), and after a 429 no request is sent until `Retry-After` has passed; the header `User-Agent` as in the constraints.
- [ ] **Step 3: Run** `go test ./internal/modules/catalog/internal/infrastructure/sources`. Expected: FAIL.
- [ ] **Step 4: Implement.** The client follows `yookassa/client.go`: own `http.Client`, no redirects, `io.LimitReader`.

| Source | Request | Mapping |
|---|---|---|
| Shikimori | `POST https://shikimori.io/api/v3/titles/graphql`, the number as a GraphQL variable | `tv`, `ova`, `ona`, `special`, `tv_special` → `anime_series`; `movie` → `anime_movie`; `manga`, `one_shot` → `manga`; `manhwa`; `manhua`; `light_novel`, `novel` → `light_novel`. `anons` → `announced`, `released` and `discontinued` → `completed`, `paused` → `hiatus`. Poster `originalUrl` |
| Steam | `GET https://api.steampowered.com/IStoreBrowseService/GetItems/v1/`, in Russian and in English | `type` 0 only. Poster: `asset_url_format` with `library_capsule`. Early access by tag 493. Tag numbers → genres: a constant map (checked with `GetTagList` on 2026-12-30) |
| Open Library | `GET https://openlibrary.org/{works,books,authors}/<id>.json`, at most 3 authors | `book`, source `openlibrary`. Cover `https://covers.openlibrary.org/b/id/<n>-L.jpg`. Russian title and text come in Task 3 |

- `genres.go` holds pairs "whole word or phrase → code", codes only from the catalog's 42; game-only codes (`shooter`, `rpg`, `strategy`, `simulation`, `casual`, `racing`, `puzzle`, `platformer`, `fighting`, `roguelike`, `survival`, `visual novel`, `mmo`) only for games. At most 10.
- Texts longer than the limits of the domain are cut by runes at a space; names over the limit are dropped.

- [ ] **Step 5: Run** the same command with `-race`. Expected: PASS.
- [ ] **Step 6: Commit** `feat(catalog): read titles from Shikimori, Steam and Open Library`

### Task 3: Wikidata and Wikipedia

**Files:**
- Create: `internal/modules/catalog/internal/infrastructure/sources/{wikidata.go,wikidata_test.go}`, more `testdata/`
- Modify: `sources.go`, `openlibrary.go`

**Interfaces:**
- Consumes: `client`, `genresOf`
- Produces: `Fetch` for the remaining sites; `(*Sources) russianBook(ctx, workID string) (title, description, article string)`, empty when Wikidata has nothing or does not answer

- [ ] **Step 1: Failing tests** on saved answers:
  - Kinopoisk 535341 → `movie`, source `wikidata`, id `Q595`, title "1+1", original "The Intouchables", country `FR`, year 2011, runtime 112, genres drama, comedy, biography, directors in both languages in the same order, links `wikipedia`, `imdb`, `tmdb`, `kinopoisk`.
  - IMDb tt2861424 → `cartoon_series`; tt10919420 → `dorama`, `completed`; TMDB tv 1396 → `series`, 5 seasons, 62 episodes; IMDb tt2301451 (an episode) → `unsupported_kind`.
  - IMDb tt0245429 (anime film with a MyAnimeList number 199) → the same draft as Shikimori 199. The same without the number → `use_shikimori`.
  - Wikipedia "Watchmen" → `comic`, although it also has an Open Library number; ru "Мастер и Маргарита" → `book`, source `openlibrary`, id `OL676009W`, title "Мастер и Маргарита"; a person → `unsupported_kind`; a missing article, a disambiguation page → `not_found`.
  - No Russian label → title is the English one, no original title. No dates → no year, `completed`. No IMDb number → no poster.
  - `russianBook` with a silent Wikidata → the book is still returned with its original title.
  - Two parallel `Fetch` → the test server never sees two Wikimedia requests at once.
- [ ] **Step 2: Run.** Expected: FAIL.
- [ ] **Step 3: Implement.**
  1. Number → item: `POST https://query.wikidata.org/sparql`, `SELECT DISTINCT ?i WHERE { ?i wdt:<P> "<id>" } LIMIT 3`; `P345` IMDb, `P2603` Kinopoisk, `P4947` TMDB film, `P4983` TMDB series, `P648` Open Library. The number has passed the pattern of Task 1; the lowest item number wins when several match.
  2. Wikipedia → item: `GET https://<ru|en>.wikipedia.org/w/api.php`, `prop=pageprops|extracts&redirects=1&exintro=1&explaintext=1&formatversion=2`; `wikibase_item`, and the text is kept.
  3. Item → facts: one query, a `UNION` of rows `?k ?v ?o ?lang` with the item as a constant (never a variable with `P31/P279*`: this is what ran into the time limit): `P31`, `P345`, `P2603`, `P4947`, `P4983`, `P4086`, `P4087`, `P648`, `P577`, `P580`, `P582`, `P2437`, `P1113`, `P2047`, `P495/P297`, labels in ru and en, English labels of `P136`, ru and en labels of `P57`, `P50`, `P161`, both articles; `LIMIT 1000`. People are paired by `?o`, at most 20.
  4. Texts of the articles not read yet, by the same request as in 2.

  Kind, the first line that fits:

| Condition | Result |
|---|---|
| a class or genre label with "pornographic" or "hentai" | `adult` |
| `P4086` / `P4087` present | Shikimori with this number |
| Q1107, Q20650540, Q63952888, Q220898, Q8274, Q21198342, Q21202185, Q747381, Q104213567 | `use_shikimori` |
| Q1004, Q2831984, Q14406742, Q725377, Q838795, Q1760610, Q3297186, Q213369 | `comic` |
| Q202866, Q29168811 | `cartoon_movie` |
| Q117467246, Q581714 | `cartoon_series` |
| Q11424, Q506240, Q24862 | `movie` |
| Q5398426, Q1259759, Q526877 | `dorama` when the first country is JP, KR, CN, TW or TH, otherwise `series` |
| Q7725634, Q571, Q8261, Q47461344, Q49084, Q277759, Q1667921 | `book`; with `P648` ending in `W`, Open Library with this number |
| anything else | `unsupported_kind` |

  Status: an end or a film's date in the past → `completed`; a start or a date in the future → `announced`; a series with a start and no end → `ongoing`.
  Poster: `https://images.metahub.space/poster/medium/<imdb>/img`, kept only when a `HEAD` answers 200 with an image type (an unknown number answers 307).

- [ ] **Step 4: Run** with `-race`. Expected: PASS.
- [ ] **Step 5: One live check by hand**, a build-tagged test `//go:build live` that runs every link of Task 1 once, one after another. Expected: every draft passes `domain.NewImported`, each look-up under 12 seconds. Report the slowest.
- [ ] **Step 6: Commit** `feat(catalog): read films, series, comics and books through Wikidata`

### Task 4: Looking up and adding

**Files:**
- Create: `internal/modules/catalog/internal/application/command/{add_by_link.go,add_by_link_test.go}`, `internal/modules/catalog/internal/infrastructure/drafts/redis.go`
- Modify: `application/ports/repository.go`, `infrastructure/{read,write}/repository.go`, `delivery/http/{handler.go,routes.go}`, `internal/modules/catalog/module.go`, `internal/app/modules.go`
- Test: `delivery/http/handler_test.go`, `infrastructure/write/repository_integration_test.go`

**Interfaces:**
- Consumes: `domain.ParseSourceLink`, `Sources.Fetch`, `billing.IsUltimate`, `ratelimit.Allow`
- Produces: `(*AddByLinkHandler) Lookup(ctx, userID uuid.UUID, url string) (Lookup, error)`, `Add(ctx, userID uuid.UUID, url string) (item ports.MediaObject, created bool, err error)`; `type Lookup struct { Existing *ports.MediaObject; Candidate *domain.MediaObject; Similar []ports.MediaObject }`
- Produces: `Reader.ByExternal(ctx, source, id string) (ports.MediaObject, error)` over `catalog_items`; `Reader.SameName(ctx, typeCode, title string, limit int)`, case-insensitive equality with `title` or `original_title`, limit 3; `Writer.LockAdder(ctx, userID)`, `Writer.AddedSince(ctx, userID, since time.Time) (int, error)`
- Produces (used by Tasks 6-7): `POST /v1/media-objects/lookup` → `{"existing": <title>|null, "candidate": {"title","originalTitle","type","posterUrl","releaseYear","countries","source":{"kind","url"}}|null, "similar": [<title>]}`; `POST /v1/media-objects` → 201 or 200 with a title as `GET /v1/media-objects/:type/:id` gives it, without the rating

- [ ] **Step 1: Failing command tests** with fakes:
  - no subscription → `ultimate_required`, the source is not asked; the check itself fails → the error is returned, not taken for "no".
  - a bad link → refused before the limit is counted; look-up 31 within an hour → `ErrRateLimited`; Redis down → `ErrSourceUnavailable`.
  - an existing title → `Existing`, nothing is counted as added, and for Shikimori, MyAnimeList, Steam and an Open Library work the source is not even asked; a title that is new → `Candidate` and up to 3 `Similar`.
  - `Add` after `Lookup` → the source is asked once; `Add` without it → asked by `Add`; a failed read is not cached.
  - the inactive type → `unsupported_kind`.
- [ ] **Step 2: Failing integration tests:** the 10th passes, the 11th → `ErrTitlesLimit`; at 9, two parallel `Add` of different titles → one passes; two people add one title at once → one row, `created` true and false, both get the same id; an imported row is found by `mal_anime`/`5114`; the event `media_object.created` is written with the row and not without it; `created_by` is set.
- [ ] **Step 3: Run.** Expected: FAIL.
- [ ] **Step 4: Implement.** `Add`: read the draft → transaction (`pg_advisory_xact_lock` on the person, count, `Save`, event) → on the unique violation, outside the transaction, `ByExternal`. Key of a kept draft: `catalog:draft:<site>:<sha256 of the id>`, one hour, JSON of `domain.Draft`; it passes `NewImported` again when read. The catalog module gets `Auth`, `Users`, `Ultimate`, `Redis`, `SiteURL` in `Dependencies`; the user is resolved as in `battles`.
- [ ] **Step 5: HTTP tests:** 401 for a guest; a body over 8 KB → 413; `{"url":…,"title":"x"}` → the title of the source is used; every reason in `details.reason`; `Cache-Control: no-store`; `Accept-Language: en` gives the English title.
- [ ] **Step 6: Run** the catalog module with `-race` and a database, then `go test ./...`. Expected: PASS.
- [ ] **Step 7: Commit** `feat(catalog): add titles by a link for subscribers`

### Task 5: The owner's list and removal

**Files:**
- Create: `migrations/00058_battle_options_unlink.sql`, `application/query/added.go`, `application/command/delete_added.go`, `internal/platform/database/battle_options_unlink_integration_test.go`
- Modify: catalog `ports`, `read`, `write`, `delivery/http/{handler.go,routes.go}`, `module.go`

**Interfaces:**
- Produces: `GET /v1/admin/media-objects/added?cursor=&limit=` → `{"items":[<title> + "addedAt","addedBy":{"id","username"}],"nextCursor"}`; `DELETE /v1/admin/media-objects/:type/:id?force=true` → 204; 404 for an unknown or imported title; 409 `HAS_REVIEWS` or `IN_LIBRARIES` with `details.count`

- [ ] **Step 1: Failing tests:** without the token → 401; two pages without repeats when dates are equal; an imported title is neither listed nor removed; a review and a draft → `HAS_REVIEWS` also with `force`; two libraries → `IN_LIBRARIES`, count 2, and 204 with `force`; a tier list keeps the item without the link; a battle option keeps its title and picture, `media_object_type` and `media_object_id` are NULL; a removed title can be added again; `createdBy` is absent from search, detail, look-up and adding.
- [ ] **Step 2: Run.** Expected: FAIL.
- [ ] **Step 3: Implement.** The migration: one function `catalog_item_unlink_battles()` and an `AFTER DELETE` trigger on each of the 14 tables, by the pattern of `catalog_item_drop_completions` in `00045`; Down drops them. Removal: one transaction, `SELECT … FOR UPDATE` of the row, counts, `DELETE`; a review that slips in is caught as `23503` → `HAS_REVIEWS`. `itemJSON` loses `CreatedBy`.
- [ ] **Step 4: Run** `go test -race ./...` with the database, and the migration up, down and up. Expected: PASS.
- [ ] **Step 5: Commit** `feat(catalog): let the owner see and remove added titles`

## Release part 2: the app (review-app)

### Task 6: The window, the search page and the new review

**Files:**
- Create: `src/features/add-title/{index.ts,ui/AddTitle.tsx,ui/AddTitle.css,model/addTitleError.ts,model/addTitleError.test.ts}`, `src/entities/review/api/{parseTitleLookup.ts,parseTitleLookup.test.ts}`, `server/add-title.test.mjs`
- Modify: `src/entities/review/{api/reviewsApi.ts,index.ts}`, `src/pages/SearchPage/ui/SearchPage.tsx`, `src/pages/CreateReviewPage/ui/CreateReviewPage.tsx`

**Interfaces:**
- Consumes: the two requests of Task 4
- Produces: `lookupTitle(url: string, signal?: AbortSignal): Promise<TitleLookup>`, `addTitle(url: string): Promise<MediaObjectSummary>`
- Produces: `<AddTitleLine onOpen={() => void} />` (a button for a subscriber, `UltimateNote` for a known absence of the subscription, a link to `/ultimate` for a guest); `<AddTitleForm typeCode?: string onPick={(media: MediaObjectSummary) => void} onBack={() => void} />`; `<AddTitleDialog open onOpenChange onPick />`, the form in the shared `Modal`

- [ ] **Step 1: Failing unit tests.** The parser refuses a `javascript:` source address and an unknown type, accepts a candidate without a year, a cover and an original title. `addTitleErrorText` has its own text in both languages for each reason, for `RATE_LIMITED`, `TITLES_LIMIT` ("Сегодня уже добавлено 10. Следующее можно добавить позже.") and `SOURCE_UNAVAILABLE` ("Источник не отвечает. Попробуйте позже."); an unknown reason gives the general text.
- [ ] **Step 2: Failing page tests** in `server/add-title.test.mjs`:
  - search without results and with results → the line "Нет нужного? Добавить по ссылке"; a guest and a person without a subscription get a link to `/ultimate` and no window.
  - a link → the card with the title, "Фильм · 1997 · Россия" and a visible link to the source with `rel="noopener noreferrer nofollow"`; "Добавить в каталог" → one `POST` whose body is only `{url}`, then the address of the title.
  - two quick presses → one request; closing the window during a look-up → nothing opens later.
  - `existing` → "Уже есть в каталоге" and "Открыть", no adding; `similar` → "Может быть, это оно?" with a choice, and adding is still there.
  - a refusal → `role="alert"`, the link stays in the field and the field has the focus; `ultimate_required` → the way to `/ultimate`.
  - in a new review the added title becomes the chosen one and the editor opens.
- [ ] **Step 3: Run** `npm test` and the new file. Expected: FAIL.
- [ ] **Step 4: Implement.** The field is `type="url"`, `maxLength` 2048, in a `<form>`, so Enter works. Accepted sites are named under the field. After adding, the queries `["search"]`, `["media-objects"]` and `["list-catalog-search"]` are invalidated. Country and type names come from the helpers of the title page.
- [ ] **Step 5: Run** all frontend checks. Expected: PASS.
- [ ] **Step 6: Commit** `feat(catalog): add a title by a link from the search and a new review`

### Task 7: Tier lists and battles

**Files:**
- Modify: `src/features/search-catalog/ui/{CatalogItemPicker.tsx,CatalogItemPicker.css}`
- Test: `server/{template-editor,battle-editor}.test.mjs`

- [ ] **Step 1: Failing tests:** the line is under the hits and under "Ничего не найдено"; pressing it replaces the content of the same window (one `role="dialog"`), "Назад" returns to the typed search; an added film goes into a mixed template and into a battle option; in a template for manga a film is shown with "Это фильм, а шаблон — для манги" and cannot be added to the catalog from here; a title already in the template is not added twice; a full template offers no adding; the rest of the form is unchanged.
- [ ] **Step 2: Run.** Expected: FAIL.
- [ ] **Step 3: Implement** with `AddTitleForm` and `typeCode`; `onPick` calls the existing `onAdd`. `UltimateNote` opens a new tab on the website, so the form stays.
- [ ] **Step 4: Run** all frontend checks. Expected: PASS.
- [ ] **Step 5: Commit** `feat(lists): add a title by a link from the catalog window`

### Task 8: Ultimate page

**Files:** Modify: `src/pages/UltimatePage/ui/UltimateShowcase.tsx`; test: `server/ultimate-page.test.mjs`

- [ ] **Step 1: Failing test:** a section "Свои произведения в каталоге" / "Your titles in the catalog": "Не нашли произведение? Вставьте ссылку с Кинопоиска, IMDb, Shikimori, Steam или Википедии, и оно появится в каталоге. До 10 в сутки."
- [ ] **Step 2: Implement**, after "Битвы и тир-листы". Run all frontend checks. Expected: PASS.
- [ ] **Step 3: Commit** `feat(ultimate): tell about adding titles`

## Release part 3: texts (review-api)

### Task 9: Bot terms and invoice

**Files:** Modify: `internal/app/bot/payments.go`, `internal/modules/billing/internal/application/command/create_stars_invoice.go`; tests next to them

- [ ] **Step 1: Failing tests:** the terms name adding titles by a link, up to 10 a day, and say that added titles stay after the end, in both languages; both invoice texts name it and fit 255 characters.
- [ ] **Step 2: Implement.** Run `go test ./internal/app/bot ./internal/modules/billing/...`. Expected: PASS.
- [ ] **Step 3: Commit** `feat(bot): name adding titles in the terms`

## Final check

- [ ] `go vet ./...`, `go test -race ./...` with the database, all frontend checks: every one passes.
- [ ] By hand on a temporary database with the real sources: one link of every site from all four places; an episode, a DLC, an adult title; a title already in the catalog; the 11th title; both themes, a phone and a desktop width; then the owner's list and a removal. Stop and remove everything started for it.
- [ ] One independent review of both branches with the Review Focus above. Important findings are fixed with a failing test first.
- [ ] Report to the owner. No release without their word.

## Release (only on the owner's word)

1. `review-api`: Tasks 1-5. Check: the site as before, `POST /v1/media-objects/lookup` answers 401 to a guest, every source answers the site's server.
2. `review-app`: Tasks 6-8. Check: the search page, the Ultimate page, a new review and both editors open.
3. `review-api`: Task 9.
4. The owner adds one title of each kind from a subscriber's account and removes one.
