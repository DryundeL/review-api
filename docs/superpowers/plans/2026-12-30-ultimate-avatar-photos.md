# review-hub ultimate, Stage 2 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Subscribers get their own avatar photo and photos between the paragraphs of a review; the owner can read complaints about reviews and remove any uploaded photo.

**Architecture:** A photo in a review is a canonical `<img>` inside the existing body text, written only by the server from its own record. The avatar is a column on `users`, read everywhere through the SQL function `user_photo(users)`. Files nobody uses any more are "released" and removed by the existing worker job a day later, which first checks every place that may still use them.

**Tech Stack:** Go, Echo v4, pgx v5, Goose; React 19, TipTap 2, Radix Dialog, react-query in `review-app`. No new dependencies.

**Spec:** `docs/superpowers/specs/2026-12-30-ultimate-avatar-photos-design.md`

## Global Constraints

- At most 10 photos in a review, 300 KB each (existing upload limit). Avatar: own upload, square, at most 512 px and 100 KB (102400 bytes).
- The only stored form of a photo, both sides: `<img src="/storage/images/<uuid>.<jpg|png|webp>" width="<w>" height="<h>">`, outside every other tag. Values from the client are never stored.
- `MEDIA_PUBLIC_PREFIX` must stay `/storage`: the app accepts no other address of an upload.
- The end of a subscription hides the avatar and refuses new photos. It never removes a photo from a review.
- A photo is a spoiler when it stands between `||` marks. Marks alone are not text; photos are not characters.
- Text of the 50,000 characters limit stays in the terms as it is.
- Logs carry ids only. Admin requests use the existing `X-Admin-Token` middleware, attached per route.
- Code, comments and commits in English; UI and bot texts in Russian and English through `tr(ru, en)`.
- Work on branch `ultimate-stage-2`, created from the current HEAD, in both repositories; one commit per task. Nothing is pushed without the owner's word: a push to `main` deploys.
- Do not touch the deleted `docs/frontend-*.md` (review-api) and the untracked `.claude/` (review-app). Stage files by path.
- Integration tests: `set -a && . ./.env && set +a && TEST_DATABASE_URL="postgres://${DB_USER}:${DB_PASSWORD}@localhost:5432/review_test?sslmode=disable" go test -race ./<package>`. Never print `.env`.
- Frontend checks: `npm test`, `npm run test:ssr`, `npm run lint`, `npm run build`, run in parallel. A test file in a new folder must be added to the `test` script of `package.json`.

**Three refinements of the spec**, found while planning:

1. No "feature reported by the server" flag. The frontend is released in two parts instead: Task 1 before the backend, Tasks 6 to 8 after it. The buttons do not exist until the server works.
2. "Never release an image used by a tier list or a battle" is checked by the worker right before deleting, together with avatars and all reviews of the owner. One check covers the same photo in two reviews too.
3. The sideways-photo bug sits in the shared `compressImage`, so the fix (JPEG is always redrawn) also reaches tier lists and battles.

## Review Focus

1. The same photo stands in two reviews, or in a review and as the avatar, and is removed from one → the file stays (Task 2).
2. A photo published months ago is removed and brought back with "undo" after an autosave → it still works, the day counts from the removal (Tasks 2, 4).
3. A photo is cut and pasted lower in the same review → it is kept (Task 6).
4. The owner removed a photo that is still in someone's draft → the author reads which problem it is, deletes it and saves (Tasks 4, 6).
5. The subscription ends while the editor is open and a new photo is added → a clear message with a link, the text stays, saving resumes after payment (Tasks 4, 6).

## Files

| Path | Responsibility |
|---|---|
| `migrations/00056_avatar_photos.sql` | columns, `user_photo` |
| `internal/modules/media/` | release, admin removal, safe cleanup |
| `internal/modules/users/internal/application/command/avatar.go` | set and remove the avatar |
| `internal/modules/reviews/internal/domain/body.go` | body parser, moved from `review.go`, with photos |
| `internal/modules/reviews/internal/application/command/photos.go` | attach, "new photo" rule, release |
| `review-app/src/shared/ui/PhotoViewer/` | one photo on the whole screen |
| `review-app/src/widgets/ReviewEditor/{photoNode.ts,PhotoView.tsx}` | the photo block of the editor |
| `review-app/src/features/change-avatar/` | crop window |

---

### Task 1: The app understands stored avatars and photos (review-app)

Released first. Nothing visible changes.

**Files:**
- Modify: `src/shared/api/authPayload.ts`, `src/entities/user/api/parseProfile.ts` (2 places), `src/entities/search/api/parseSearch.ts:120`, `src/entities/battle/api/parseBattles.ts:71`, `src/entities/list/api/parseLists.ts:21`, `src/entities/review/api/{parseRemote.ts:217,parseComments.ts}`: `safeHttpsUrl` → `displayImageUrl` for `photoUrl` only, never for posters (notifications already do it)
- Modify: `src/shared/lib/reviewHtml.ts`, `src/shared/lib/reviewBody.ts`, `src/shared/ui/SpoilerText/{SpoilerText.tsx,SpoilerText.css}`, `src/pages/ReviewPage/ui/ReviewPage.tsx`
- Create: `src/shared/ui/PhotoViewer/{PhotoViewer.tsx,PhotoViewer.css,index.ts}`
- Test: the parser tests next to each file, `src/shared/lib/reviewHtml.test.ts`, `src/shared/lib/reviewBody.test.ts`, `server/ssr.test.mjs`

**Interfaces:**
- Produces, `reviewHtml.ts`: `type ReviewPhoto = { src: string; width: number; height: number }`; node `{ kind: "photo"; photo: ReviewPhoto; spoiler: boolean }` in `ReviewHtmlNode`; `reviewPhotos(body: string): ReviewPhoto[]`
- Produces, `reviewBody.ts`: `sanitizeReviewBody` keeps canonical photos; `bodyHasText` ignores `||`; `spoilerEditorHtml` sets `data-spoiler="true"` on a photo between marks
- Produces: `SpoilerText` props `photoTitle?: string`, `onPhotoOpen?: (index: number) => void`; `PhotoViewer({ photos, index, title, onClose })`

- [ ] **Step 1: Failing parser tests**, with `P = '<img src="/storage/images/11111111-1111-4111-8111-111111111111.webp" width="640" height="480">'`:

```ts
assert.deepEqual(parseReviewBodyHtml(`<p>a</p>${P}`)?.[1], {
  kind: "photo", spoiler: false,
  photo: { src: "/storage/images/11111111-1111-4111-8111-111111111111.webp", width: 640, height: 480 },
});
for (const bad of [
  '<img src="https://evil.example/a.png" width="1" height="1">',
  '<img src="/storage/../a.webp" width="1" height="1">',
  '<img src="/storage/shop/a.webp" width="1" height="1">',
  P.replace("<img", '<img onerror="x()"'),
  P.replace('width="640"', 'width="99999"'),
]) assert.equal(parseReviewBodyHtml(bad), null);
// a photo between marks is a spoiler, its neighbours are not
const nodes = withSpoilers(parseReviewBodyHtml(`<p>a</p>||${P}||<p>b</p>`)!);
assert.deepEqual(nodes.filter((n) => n.kind === "photo").map((n) => n.spoiler), [true]);
assert.equal(reviewVisibleText(`<p>a</p>||${P}||<p>b</p>`), "a b");
assert.equal(bodyHasText(`||${P}||`), false);
assert.equal(sanitizeReviewBody(`<p>a</p>${P}`), `<p>a</p>${P}`);
assert.equal(sanitizeReviewBody('<p>a</p><img src="data:image/png;base64,AA">'), "<p>a</p>");
```

- [ ] **Step 2: Run** `npm test`. Expected: the new tests fail.
- [ ] **Step 3: Implement.** `parseReviewBodyHtml` matches a second sticky expression for exactly the canonical form (width and height 1 to 4096). In `withSpoilers` and `spoilerEditorHtml` a photo counts as one character of the joined text, otherwise the four marks around it read as an empty spoiler. DOMPurify lets `data:` through on `img`, so after sanitizing drop every `img` whose `src` or sizes do not fit the canonical form.
- [ ] **Step 4: Avatar parsers.** In each parser test add: `photoUrl: "/storage/images/<uuid>.webp"` is kept; `"javascript:alert(1)"` and `"http://a/b.jpg"` are dropped. Check nothing is left: `grep -rn "safeHttpsUrl(" src | grep -i photo` prints only `ProfilePage.tsx` (the search engine image needs an absolute address).
- [ ] **Step 5: Render.** `SpoilerText` shows a photo as `<button class="review-photo">` with `AppImage` inside, `width`/`height` set, `loading="lazy"`, `alt` `Фото N, обзор «{title}»` / `Photo N, review of {title}`. A spoiler photo is covered with "Спойлер" / "Нажмите, чтобы показать" and does not load its file until pressed; the first press opens the cover, the next one opens the viewer. A failed file is replaced by "Фото недоступно" / "Photo unavailable". Only phrasing elements, so the markup is valid inside any tag.
- [ ] **Step 6: Viewer.** Radix `Dialog` over the whole screen, a "Закрыть" button, "N из M", `object-fit: contain`. `ReviewPage` opens it by pushing a history entry with `state.photo = index` and closes it with `navigate(-1)`, so the back gesture works; the page must not scroll. Hidden spoiler photos are not reachable in it.
- [ ] **Step 7: SSR test** in `server/ssr.test.mjs`: a review with one open and one spoiler photo has one `<img` with the open `src` in the article, no second `src`, and a description without markup.
- [ ] **Step 8: Run** all frontend checks. Expected: PASS.
- [ ] **Step 9: Commit** `feat(reviews): show photos in a review and stored avatars`

### Task 2: Migration, release and admin removal of files (review-api)

**Files:**
- Create: `migrations/00056_avatar_photos.sql`, `internal/modules/media/internal/application/command/{release_images.go,remove_image.go}`
- Modify: `internal/modules/media/module.go`, `.../application/ports/ports.go`, `.../infrastructure/write/repository.go`, `.../delivery/http/{handler.go,routes.go}`, `internal/app/modules.go` (`Admin: admin`; create `mediaMod` before `reviewsMod`)
- Test: `.../infrastructure/write/repository_integration_test.go`, `.../application/command/remove_image_test.go`, `.../delivery/http/handler_test.go`

**Interfaces:**
- Produces: `func (m *Module) ReleaseImages(ctx context.Context, ownerID uuid.UUID, ids []uuid.UUID) error` (joins the caller's transaction; unknown and foreign ids are ignored; empty list is a no-op)
- Produces: `DELETE /v1/admin/media/images/:id` → 204, 404 `NOT_FOUND`; repeating it is 204
- Produces: SQL `user_photo(users) RETURNS text`, `users.avatar_image_id`, `media_images.released_at`, `media_images.removed_at`

- [ ] **Step 1: Migration.** The function body needs `-- +goose StatementBegin/End`:

```sql
ALTER TABLE media_images ADD COLUMN released_at TIMESTAMPTZ NULL, ADD COLUMN removed_at TIMESTAMPTZ NULL;
ALTER TABLE users ADD COLUMN avatar_image_id UUID NULL REFERENCES media_images (id) ON DELETE SET NULL;
-- shortcut: /storage is MEDIA_PUBLIC_PREFIX written out, replace the function if the prefix ever changes
CREATE FUNCTION user_photo(u users) RETURNS text LANGUAGE sql STABLE AS $$
    SELECT COALESCE(
        (SELECT '/storage/' || m.storage_key FROM media_images m
         WHERE m.id = u.avatar_image_id AND m.removed_at IS NULL
           AND EXISTS (SELECT 1 FROM ultimate_users s WHERE s.user_id = u.id)),
        u.photo_url)
$$;
```

Down drops the function, then the three columns.

- [ ] **Step 2: Failing integration tests** (real schema, times set with `UPDATE`):
  - `TestReleasedImageLivesOneDay`: uploaded 90 days ago, attached, released now → `LockUnattached` with a cutoff of now − 24 h returns nothing; `released_at` set to 25 h ago → returned.
  - `TestAttachAfterRelease`: released, attached again → `attached_at` set, `released_at` null, never collected.
  - `TestUsedImageIsNeverCollected`, one case each: `list_template_items.image_id`, `battle_options.image_id`, `users.avatar_image_id`, `reviews.body`, `reviews.draft_body` still use an image released 25 h ago → not returned; an unused one in the same batch is returned.
  - `TestReleaseIgnoresForeignImages`: another owner's id → no error, the row is unchanged.
  - `TestRemovedImage`: after removal `Attach` does not return it, `user_photo` of a subscriber falls back to `photo_url`, the row still exists.
- [ ] **Step 3: Implement.** Release sets `attached_at = NULL, released_at = NOW()` for the owner's rows with `attached_at IS NOT NULL`. `Attach` adds `AND removed_at IS NULL` and sets `released_at = NULL`. `LockUnattached` becomes `attached_at IS NULL AND COALESCE(released_at, created_at) < $1` plus five `NOT EXISTS`; the two review checks compare within `author_id = owner_id` by `LIKE '%' || m.id || '%'`; lock with `FOR UPDATE OF m SKIP LOCKED`. `DeleteByIDs` stays.
- [ ] **Step 4: Admin removal.** In one transaction: lock the row, delete the file, set `removed_at = COALESCE(removed_at, NOW())`; a failed file delete rolls back and answers 500. Log `slog.InfoContext(ctx, "admin action", "action", "media.remove_image", "target", "image", "id", id)`. HTTP tests: no admin token → 401 and nothing deleted; bad id → 404; existing → 204.
- [ ] **Step 5: Run** the media integration tests and `go test ./...`. Expected: PASS.
- [ ] **Step 6: Commit** `feat(media): release unused images and remove one by admin request`

### Task 3: Custom avatar (review-api)

**Files:**
- Create: `internal/modules/users/internal/application/command/avatar.go`, `avatar_test.go`
- Modify: users `module.go`, `application/ports/repository.go`, `infrastructure/{read,write}/repository.go`, `delivery/http/{handler.go,routes.go}`, `internal/app/modules.go`
- Modify, `u.photo_url` → `user_photo(u)` (`tu` likewise): `lists/.../read/{lists.go,templates.go,results.go,reactions.go}`, `search/.../read/repository.go`, `social/.../read/repository.go`, `feed/.../read/repository.go`, `battles/.../read/repository.go`, `reviews/.../read/{reviews.go,comments.go}`, `users/.../read/repository.go`, `notifications/.../write/repository.go`
- Test: `internal/http/routes/ultimate_cosmetics_integration_test.go`

**Interfaces:**
- Consumes: `AttachImages`, `ReleaseImages`, `billing.Module.IsUltimate(ctx, userID) (bool, error)`
- Produces: `func (m *users.Module) SetAvatarSources(images ImageStore, ultimate UltimateLookup)`, called in `WireModules` like `SetCosmetics`
- Produces: `PUT /v1/profile/avatar` `{"imageId":"<uuid>"}` and `DELETE /v1/profile/avatar`, both answer 200 with the body of `GET /v1/profile`; that body gets `hasCustomAvatar: bool`, only in one's own profile, true also after the subscription ended, false when the image was removed by the owner of the site
- Errors: 403 `ULTIMATE_REQUIRED`; 422 `VALIDATION_ERROR` with `details.field = "imageId"` and `reason` `not_found` or `invalid` (not square, over 512 px, over 102400 bytes)

- [ ] **Step 1: Failing command tests**: no subscription → `ULTIMATE_REQUIRED`, nothing attached; 512×512 of 102400 bytes accepted; 513×513, 512×511 and 102401 bytes → `invalid`; foreign id → `not_found`; replacing releases the old id only; the same id twice releases nothing; `DELETE` works without a subscription and twice in a row.
- [ ] **Step 2: Implement.** Ask `IsUltimate` before the transaction. Inside: lock the user row, attach, check sizes, update `avatar_image_id`, release the previous id. A failed check rolls the attach back.
- [ ] **Step 3: Failing "everywhere" test** next to `TestUltimateCosmeticsEverywhere`, reusing `authorObjects` and its list of requests plus the notifications inbox: alice has a Telegram photo and an avatar. With a subscription every `photoUrl` of hers is `/storage/images/<id>.webp`; with an expired one every value is the Telegram photo; after `EnsureUser` with a new Telegram photo and a subscription it is the avatar again.
- [ ] **Step 4: Replace the reads.** Check: `grep -rnE "\bt?u\.photo_url" internal --include='*.go'` prints nothing. The people search counts followers of every match in an inner query: join `users` again for the top rows and call the function there, as the comment about cosmetics asks. `EnsureUser` keeps writing `users.photo_url`.
- [ ] **Step 5: Run** integration tests of `internal/http/routes` and of the seven changed modules. Expected: PASS.
- [ ] **Step 6: Commit** `feat(users): custom avatar for subscribers`

### Task 4: Photos in the review text (review-api)

**Files:**
- Create: `internal/modules/reviews/internal/domain/{body.go,body_test.go}`, `internal/modules/reviews/internal/application/command/{photos.go,photos_test.go}`
- Modify: `domain/review.go`, `command/{create_review,save_draft,publish_review,delete_review}.go`, `infrastructure/write/reviews.go`, reviews `module.go`, `internal/app/modules.go`, existing constructor calls in tests
- Test: `infrastructure/write/editor_integration_test.go`, `delivery/http/reviews_test.go`

**Interfaces:**
- Consumes: `AttachImages`, `ReleaseImages`
- Produces, domain: `type Photo struct { URL string; Width, Height int }`; `Draft.Photos map[uuid.UUID]Photo`; `Review.PublicBody string` (read by `ReviewRepository.get`); `BodyPhotoIDs(body string) []uuid.UUID` (distinct, in order); `MaxPhotos = 10`; reasons `too_many_photos`, `photo_not_found`, `ultimate_required`
- Produces, command: `type PhotoStore interface { AttachImages(...); ReleaseImages(...) }` with the module signatures; `reviews.Dependencies.Images`

- [ ] **Step 1: Failing domain tests**, `id` in `Photos` as `{URL: "/storage/images/<id>.webp", Width: 640, Height: 480}`:

| Body | Result |
|---|---|
| `<p>a</p><img src="/storage/images/<id>.webp" width="9999" height="1"><p>b</p>` | stored with `width="640" height="480"` |
| same with `/>`, without sizes, attributes in another order | the same canonical form |
| `<p>a<img …></p>`, `<ul><li><img …></li></ul>` | `invalid` |
| `src` of `https://evil.example/<id>.webp`, `/storage/shop/a.webp`, `data:…`; extra `onerror`, `alt`, `style`; `src` twice | `invalid` |
| id not in `Photos` (also when the map is nil) | `photo_not_found` |
| 11 photos, also 11 times one id | `too_many_photos` |
| `<p>a</p>` + `\|\|<img …>\|\|` | accepted; `has_spoilers` SQL is true (integration) |
| `\|\|<img …>\|\|` alone, then publish | `body` / `required` |
| 50,000 characters and 10 photos with the Ultimate limit | accepted |

- [ ] **Step 2: Implement `parseBody`** in `body.go`. It tracks open tags to refuse a photo inside one (a stray closing tag never takes the count below zero). `Publish` reads the photos from the stored text itself: they were checked on save.
- [ ] **Step 3: Failing command tests**:
  - without a subscription: a new photo → `ultimate_required`; a photo already in the draft or only in the public text → saved, also moved to another place; removing one → saved
  - a draft with photos is published after the subscription ended → published
  - a foreign, unknown or removed id → `photo_not_found`, nothing stored, nothing released
  - save: ids of the old draft that are neither in the new draft nor in the public text are released; publish: ids of the old public text that are not in the new one are released; delete: ids of both are released
  - create when a review of this work already exists → that review is returned, the photos stay unattached
- [ ] **Step 4: Implement `photos.go`** and use it in the four commands. Create and delete now run in a transaction; delete locks with `GetForUpdate` and keeps its answers (404, 403). `IsUltimate` is asked once, before the transaction, for both the text limit and new photos. Create undoes the attach by returning an internal error from the transaction when the row already exists.
- [ ] **Step 5: Integration test** in `editor_integration_test.go`: save with a photo → publish → save without it (attached) → publish (released) → save with it again (attached, `released_at` null).
- [ ] **Step 6: HTTP test**: each new reason arrives as 422 with `details.field = "body"`.
- [ ] **Step 7: Run** `go test -race ./internal/modules/reviews/...` with the database, then `go test ./...`. Expected: PASS.
- [ ] **Step 8: Commit** `feat(reviews): photos in the review text`

### Task 5: Complaints about reviews, texts and docs (review-api)

**Files:**
- Modify: reviews `application/ports`, `application/query/review_reports.go` (new), `infrastructure/read/reviews.go`, `delivery/http/{reviews.go,routes.go}`, `module.go`
- Modify: `internal/app/bot/payments.go` (`termsMessage`), `internal/modules/billing/internal/application/command/create_stars_invoice.go`, `README.md`, `deploy/README.md`
- Test: next to each

**Interfaces:**
- Produces: `GET /v1/admin/review-reports?limit=` (default 20, at most 100) → `{"items":[{"reviewId","authorId","title","status","reportsCount","reasons":["spam"],"lastReportedAt"}]}`, latest complaint first, `Cache-Control: no-store`

- [ ] **Step 1: Failing tests**: two reviews with 1 and 3 complaints → order by the last complaint, distinct reasons, a review already taken out of publication is present with `status: "draft"`; no admin token → 401.
- [ ] **Step 2: Implement** one grouped query over `review_reports`; `shortcut: no paging, add a cursor when 100 reviews with complaints are not enough`.
- [ ] **Step 3: Texts.** Replace exactly these sentences, bot and invoice:
  - RU included: `Что входит: своя аватарка, фото в обзорах, особые фоны, рамки и подложки, плашка за ником, значок и обзоры до 50 000 символов.`
  - EN included: `Included: your own avatar, photos in reviews, exclusive backgrounds, avatar frames and backdrops, a nameplate, a badge and reviews up to 50,000 characters.`
  - RU end: `После окончания: своя аватарка и оформление Ultimate скрываются и вернутся после новой оплаты. Опубликованные длинные обзоры и фото в них остаются, но сохранить правку можно только в пределах 20 000 символов и без новых фото.`
  - EN end: `After it ends: your own avatar and Ultimate cosmetics are hidden and come back after a new payment. Published long reviews and their photos stay, but an edit can only be saved within 20,000 characters and without new photos.`
  - RU invoice: `Своя аватарка, фото в обзорах, особое оформление профиля, значок и обзоры до 50 000 символов. Продлевается каждые 30 дней, пока вы не отмените.`
  - EN invoice: `Your own avatar, photos in reviews, exclusive profile cosmetics, a badge and reviews up to 50,000 characters. Renews every 30 days until cancelled.`
  - A test pins that both invoice texts have at most 255 characters, the Telegram limit.
- [ ] **Step 4: Docs.** `README.md`: the avatar requests, the photo form and reasons, both admin requests. `deploy/README.md`: how to list complaints and remove a photo, with the token passed as in the refund example; a copy may live in browsers for an hour.
- [ ] **Step 5: Run** `go vet ./... && go test ./...`. Expected: PASS.
- [ ] **Step 6: Commit** `feat(reviews): list complaints for the owner, name the new perks`

### Task 6: Photos in the editor (review-app)

**Files:**
- Create: `src/widgets/ReviewEditor/{photoNode.ts,photoNode.test.ts,PhotoView.tsx}`
- Modify: `src/widgets/ReviewEditor/{ReviewEditor.tsx,ReviewEditor.css,serialize.ts,editor.test.ts}`, `src/features/upload-media/model/{compressImage.ts,compressImage.test.ts}`, `src/pages/CreateReviewPage/ui/CreateReviewPage.tsx`, `src/features/create-review/model/validate.ts`
- Test: also `server/review-editor.test.mjs`

**Interfaces:**
- Consumes: `reviewPhotos`, `sanitizeReviewBody`, `uploadImage`
- Produces: `compressImage(file: File, maxBytes: number, redraw = false)`; `ReviewEditor` props `canAddPhotos: boolean`, `onPhotoRefused: () => void`; `MAX_REVIEW_PHOTOS = 10` in `reviewBody.ts`

- [ ] **Step 1: Failing editor tests**:
  - a body with a plain and a spoiler photo survives open → save → open without any difference
  - a document of a photo alone is saved as its `<img>`, not as an empty string
  - inserting with the cursor inside a list or a quote puts the photo after that whole block; a photo at the end is followed by an empty paragraph
  - a pasted photo that was in this review earlier in the session is kept (cut and paste); any other pasted `img` is dropped
  - toggling "Спойлер" adds and removes the `||` marks around the photo only
- [ ] **Step 2: Implement the node.** Extend `@tiptap/extension-image` with `width`, `height`, `spoiler` and its own group `photo`; the document content is `(block | photo)+`, so a photo cannot get into a list or quote. `transformPastedHTML` sanitizes, then keeps photos whose `src` is in a set that starts with the opened body and grows with uploads. Buttons "Спойлер" / "Удалить" come from `PhotoView` (React node view), reachable by keyboard; a missing file shows "Фото недоступно".
- [ ] **Step 3: `compressImage`**: a file that already fits is returned as is only when it is not `image/jpeg` and `redraw` is false. Update the test: PNG within the limit is returned, a JPEG is redrawn. The review calls it with `(file, MAX_IMAGE_BYTES, true)`.
- [ ] **Step 4: Button and counter.** A "Фото" tool button opens a file input (`image/jpeg,image/png,image/webp`), one file at a time; while it loads the button shows "Загружаем фото…" and the text stays editable; an upload is aborted when the page closes. The counter shows `Фото 2/10 · 211/50000` when there is a photo. At 10 the button says "Не больше 10 фото". With `canAddPhotos` false a press calls `onPhotoRefused`, and the page shows "Фото в обзорах доступны с review-hub ultimate. Подробнее" with the link to `/ultimate`. An unknown subscription status counts as active, as for the text limit.
- [ ] **Step 5: Errors on the page**: `too_many_photos` "Не больше 10 фото в обзоре.", `photo_not_found` "Одно из фото недоступно. Удалите его и сохраните ещё раз.", `ultimate_required` the line with the link. `ultimate_required` refreshes the subscription status, and saving resumes by itself when it becomes active, as after `too_long`. The warning on leaving also covers it.
- [ ] **Step 6: Run** all frontend checks. Expected: PASS.
- [ ] **Step 7: Commit** `feat(reviews): add photos in the editor`

### Task 7: Avatar window (review-app)

**Files:**
- Create: `src/features/change-avatar/{index.ts,api/avatarApi.ts,model/crop.ts,model/crop.test.ts,ui/AvatarDialog.tsx,ui/AvatarDialog.css}`
- Modify: `package.json` (test glob), `src/shared/api/authPayload.ts` and the session profile type (`hasCustomAvatar?: boolean`), `src/widgets/UserHeader/{UserHeader.tsx,UserHeader.css}` (`avatarAction?: ReactNode`), `src/pages/ProfilePage/ui/ProfilePage.tsx`, `src/pages/SettingsPage/ui/SettingsPage.tsx`

**Interfaces:**
- Consumes: Task 3 requests, `Modal`, `compressImage`, `uploadImage`, `refreshSessionProfile`
- Produces: `cropSquare(size: { width: number; height: number }, view: { zoom: number; x: number; y: number }): { sx: number; sy: number; side: number }`, `zoom` 1 to 4, `x` and `y` the centre as 0 to 1; the square never leaves the photo

- [ ] **Step 1: Failing crop tests**: 1000×500, zoom 1, centre 0.5/0.5 → `{sx:250, sy:0, side:500}`; centre 0/0 → `sx 0`; centre 1/1 → `sx 500`; zoom 2 → side 250; a 1×1 photo → side 1; zoom 9 is limited to 4.
- [ ] **Step 2: Implement the window** on `Modal`: choose a photo, drag with pointer events, arrows move it by keyboard, a labelled zoom slider, the round guide, "Другое фото", "Сохранить", and "Убрать моё фото" when `hasCustomAvatar`. Open the file with `createImageBitmap(file, { imageOrientation: "from-image" })`, draw the square at most 512 px, never enlarged, export PNG and pass it to `compressImage(…, 102_400, true)`. Then `uploadImage` → `PUT`. After success `refreshSessionProfile()` and `queryClient.invalidateQueries()`, because the avatar is in almost every list.
- [ ] **Step 3: Entry points.** A camera button on the avatar in one's own profile and a row "Аватарка" in the settings. Without a subscription the camera leads to `/ultimate`; a former subscriber with `hasCustomAvatar` finds "Убрать моё фото" in the settings.
- [ ] **Step 4: Errors**: 403 `ULTIMATE_REQUIRED` → the line with the link and a refreshed status; 422 → "Фото не подошло, выберите другое."; 429 → "Слишком много загрузок. Попробуйте через час." The chosen photo stays in the window.
- [ ] **Step 5: Run** all frontend checks. Expected: PASS.
- [ ] **Step 6: Commit** `feat(profile): change the avatar`

### Task 8: Ultimate page and the whole check (review-app)

**Files:** Modify `src/pages/UltimatePage/ui/{UltimatePage.tsx,UltimateShowcase.tsx,UltimateShowcase.css}`, `server/ultimate-page.test.mjs`

- [ ] **Step 1: Page.** Two showcase sections, "Своя аватарка" and "Фото в обзорах", drawn from existing pictures; the "Что входит" and "После окончания" sentences from Task 5, word for word. A test pins the four sentences.
- [ ] **Step 2: Run** all checks of both repositories, integration tests included.
- [ ] **Step 3: Try it for real**: local backend and app, a test user with a subscription row. Avatar from a sideways phone JPEG, a review with three photos and one spoiler, publish, view signed out, end the subscription, remove a photo by the admin request. Screenshots at 320, 375 and 1440 px in both themes, compared with the mockup.
- [ ] **Step 4: Commit** `feat(ultimate): show the avatar and photos on the page`

### Task 9: Release (each push needs the owner's word)

- [ ] **Step 1:** push the Task 1 commit of review-app to `main`; check that the site and a profile open.
- [ ] **Step 2:** push review-api (Tasks 2 to 5) to `main`; the migration only adds columns and a function. Check `/v1/profile` and the feed.
- [ ] **Step 3:** push the rest of review-app (Tasks 6 to 8) to `main`.
- [ ] **Step 4:** the owner tries an avatar and a review with a photo from a real account; remove a test photo by the admin request.

**Going back:** the frontend first, then the backend. The columns can stay. An old backend shows Telegram photos and refuses to save a review that already has photos, so prefer a fix over a rollback once people have added them.
