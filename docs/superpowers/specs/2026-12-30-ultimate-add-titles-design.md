# review-hub ultimate, stage 4 Design: adding titles by a link

Status: approved by the owner on 2026-12-30. Plan: `docs/superpowers/plans/2026-12-30-ultimate-add-titles.md`.

## Intent

The last stage of the subscription (see `2026-12-29-review-hub-ultimate-design.md`). A person who wants to write a review
or make a tier list and does not find the title in the catalog adds it themselves, by a link to a known site. We take the
purpose from the request; the owner asked for a source so that the details can be read from it.

## Goals

- A subscriber pastes a link, sees what will be added, confirms, and the title is in the common catalog at once.
- Every detail comes from the source. The person cannot write a title, a text or a picture.
- A title that is already in the catalog is opened and not added again.
- The owner sees what people added and can remove it.

## Non-goals and anti-goals

- No adding by hand, no editing of a title, no refreshing of titles added earlier.
- No reading of arbitrary pages: the server never opens the address a person sent.
- No AniList and no direct use of TMDB, see Sources.
- No approval queue, no points or achievements for adding.
- Nothing that is free today becomes paid.
- The end of a subscription never removes or hides an added title.

## Approaches

The owner chose 1 on 2026-12-30.

1. **At once, from known sources.** Up to 10 titles a day per person; the owner removes what does not belong.
2. **After the owner's approval.** A cleaner catalog, but a person who paid waits for each title.
3. **Any link, reading the page itself.** Covers every site, but details are poor, big sites often block robots, and opening
   arbitrary addresses from our server is dangerous.

## Sources

Terms and answers were checked on 2026-12-30.

| Titles | Links accepted | Data from | Terms |
|---|---|---|---|
| Anime, manga, manhwa, manhua, light novels | Shikimori, MyAnimeList (the numbers are the same) | Shikimori API | Paid projects are allowed; a visible link to the title's page there is required; 5 requests a second, 90 a minute |
| Films, series, doramas, cartoons, comics | Kinopoisk, IMDb, TMDB, Wikipedia (ru, en), Wikidata | Wikidata, texts from Wikipedia | Wikidata is free of rights; Wikipedia texts need a link to the article |
| Books | Open Library, Wikipedia (ru, en), Wikidata | Open Library, Russian title and text from Wikidata and Wikipedia | Small traffic only, answers should be cached |
| Games | Steam | Steam API | No explicit permission for paid projects was found |

- Kinopoisk, IMDb and TMDB are never contacted: Wikidata stores their numbers, and a title is found by the number.
- **TMDB** forbids commercial use without a paid agreement. **AniList** forbids services with anime and manga lists of
  their own. Older AniList rows of the catalog are a separate question for the owner.
- Covers: Shikimori, Steam and Open Library give their own. Films and series use the service the catalog uses today, by the
  IMDb number. No cover is not an obstacle: the title gets the usual placeholder.

## What people see

**Where it starts.** A line "Not here? Add by a link" under the results of the search page, of the new review and of
"Add from catalog" in tier lists and battles, also when nothing was found. Without a subscription it leads to the
Ultimate page, in a new tab where a form is open.

**The window.** One field for a link and the list of accepted sites. Then a card:

```
┌──────────────────────────────────────┐
│ [cover]  Брат                        │
│          Brother                     │
│          Film · 1997 · Russia        │
│          Source: Wikipedia ↗         │
│                                      │
│   [ Add to the catalog ]  [ Back ]   │
└──────────────────────────────────────┘
```

**After adding.** From the search the title page opens; in a new review the title is chosen; in a tier list or a battle it
is put into the list. In a template of one type a title of another type can be seen but not added, and the window says why.

**Already in the catalog.** The card says so and offers to open or choose it. This does not count towards the 10 a day.

**Looks the same.** If the catalog has a title of the same type with the same name, the card shows it under "Maybe this
one?". Adding stays possible: different films do share a name.

**Refusals**, each with its own text: the site is not supported; the link is not to a title; nothing found at the source;
the kind is not in our catalog (an episode, a DLC, a music video); adults only; 10 titles today; the source does not answer.

## Decisions

Calls of the author of this document, open to correction.

| Question | Decision |
|---|---|
| Who may look a link up | Subscribers only: every look-up is a request to another site |
| How many | 10 added titles in any 24 hours, 30 look-ups an hour |
| Can the person choose the type | No, the source decides. So one title cannot be added under two types |
| Live-action series from Japan, Korea, China, Taiwan, Thailand | Dorama, any other is a series |
| Anime and manga found through Wikidata | Taken from Shikimori by the number stored in Wikidata, so there is one row for one title. Without such a number: refusal with advice to use a Shikimori link |
| OVA, ONA and specials | Anime series; music videos, adverts and doujinshi are refused |
| No Russian name at the source | The English or original one is shown |
| Which details are filled | Those an import has, as far as the source gives them. For films and series also the directors and up to 20 actors |
| Genres unknown to our catalog | Left out |
| Adult titles | Refused when the source marks them: Shikimori `isCensored` or rating `rx`, Steam "adult only sexual content", pornographic films in Wikidata |
| Who added a title | Seen by the owner only. The API can return `createdBy` to anyone today; it is empty for every imported title, and will no longer be returned |

## Server

### Reading a link

1. The link is at most 2,048 characters, `https`, without a login or a port. The host must be in a fixed list, compared
   as a whole name. The number is taken from the path by a strict pattern of that site; everything else is dropped.
   Wikipedia has a name of an article instead of a number: at most 255 bytes, sent only as an encoded parameter.
2. The request goes to an address built from a constant host and the checked number or name. Redirects are not followed. A merged
   work of Open Library or item of Wikidata is answered with the new number; one such step is allowed.
3. Limits: 6 seconds for a request, 12 for the whole look-up, 4 MB for an answer. Our HTTP server cuts every answer
   after 15 seconds.
4. An answer is untrusted input. It becomes a draft and passes the same checks as an import (`domain.NewImported`): lengths,
   genres, countries, link hosts. Texts are cut to the limits and cleaned of the source's markup, for example
   `[anime=121]…[/anime]` of Shikimori. The app prints them as text, never as HTML.
5. The ready draft is kept in Redis for an hour, so confirming does not ask the source again.
6. Every request names the site and its address in `User-Agent`, as the sources demand, without an email. A 429 with
   `Retry-After` is respected. One request at a time goes to Wikimedia: our quick test requests without a contact
   address were refused with 429.

### Requests

| Request | Who | Answer |
|---|---|---|
| `POST /v1/media-objects/lookup` `{url}` | subscriber | `{existing}` or `{candidate, similar}` |
| `POST /v1/media-objects` `{url}` | subscriber | 201 with the title, or 200 with the existing one |
| `GET /v1/admin/media-objects/added?cursor=` | owner | what people added, newest first, with the nickname |
| `DELETE /v1/admin/media-objects/:type/:id` | owner | 204 |

- The client sends only the link, twice. Nothing it says about the title is used.
- Refusals are 422 with the field `url` and a reason: `ultimate_required`, `unsupported_site`, `not_a_title`, `not_found`,
  `unsupported_kind`, `use_shikimori` (anime or manga that Wikidata knows without a MyAnimeList number), `adult`. Too many
  is 429, and a silent source is 503 `SOURCE_UNAVAILABLE`.
- The subscription is asked before the look-up. If Redis is down, look-ups are refused: without the counter one person
  could use up the limits of the source for everybody.
- Saving takes a lock on the person, counts their titles of the last 24 hours and inserts, all in one transaction, so
  parallel requests cannot pass the limit. If two people add the same title, the unique index lets one through, and the
  other gets the saved title with 200.
- The row keeps the source names of the import (`mal_anime`, `mal_manga`, `wikidata`, `openlibrary`, `steam`), so
  titles imported earlier are recognised. The check looks at all types.
- `created_by` exists already. The event `media_object.created` is sent as in an import.

### Removing

- Only a title added by a person can be removed this way, not an imported one.
- With a review, a draft included, it is refused with 409: the database forbids it, and a person's text is not ours to delete.
- If people have it in their libraries, the answer is 409 with their number; `?force=true` removes it together with those
  records.
- Tier lists keep the item with its name and picture but without the link, as today. Battles do not do this yet: a
  migration adds a trigger that clears the link of an option. It is the only migration of this stage.

## Frontend

- One feature, "add a title by a link", used by the search page, the new review and the catalog picker. In the picker it
  replaces the content of the window; no window opens over a window.
- `useWithoutUltimate` and `UltimateNote` decide and draw the way to the subscription, as in stage 3.
- The window can be used from the keyboard, the refusal is announced, the field keeps the link after a refusal.
- The Ultimate page gets a section on adding titles. The bot's terms in both languages and the invoice text name it too.

## Release

1. Server with the migration. Nothing visible changes.
2. App: the window in all places and the Ultimate page.
3. The bot's terms and the invoice text.
4. Check with a real subscriber: one link of every site, one title already in the catalog, removing one title.

Rolling back the app hides the window; added titles stay and work, because they are ordinary rows of the catalog.

## Risks

- **New and rare films.** Wikidata knows about 183,000 films with a Kinopoisk number. A film it does not know is refused.
- **A source stops answering.** Open Library did not answer the site's server or the owner's computer on 2026-12-30, though it had
  answered the latter earlier that day. The window then says so; the other sources go on working.
- **Unofficial services.** Covers of films and the used Steam address have no promise behind them. If the Steam address goes
  away, games cannot be added until it is replaced.
- **The Steam store does not open on the owner's computer**, but the API address does. The design uses only the latter;
  the site's server reaches both.
- **A title removed by the owner can be added again.** If this happens, a list of forbidden titles is the next step.
- **Duplicates.** One title under two sources, for example an old AniList row and Shikimori, is only hinted at by "Maybe this one?".

## Left to the builder

The names of files and types; the lists of Wikidata classes and genres, tested on saved real answers; how requests to one
source are queued; the wording of the refusals in both languages.

## Checks

- Links: every accepted site with `www`, `m`, a language part, a query and an anchor; a look-alike host
  (`imdb.com.example.org`), a host inside the login or the path, a port, `http`, an IP address, 2,049 characters.
- Sources, on saved answers without the network: a film, a series, a dorama, a cartoon, an anime film through Wikidata, a comic,
  a book by a work and by an edition, a game; an episode, a DLC, a music video, an adult title; no Russian name, no year,
  no cover; an answer that is broken, empty, too big, too slow, 429.
- Adding: without a subscription; the 10th and 11th title; two requests at once at the limit; the same title from two people at
  once; an existing title from an import; the source silent on confirming; Redis down.
- Removing: with a review, with a draft, with library records with and without `force`, in a tier list, in a battle; an imported title.
- `createdBy` is absent from every public answer.
- Frontend: the window from all four places, a template of another type, each refusal, the keyboard, both themes, phone
  and desktop, both languages.
- All existing tests, linters and builds of both repositories. One live request to every source by hand before the release.
