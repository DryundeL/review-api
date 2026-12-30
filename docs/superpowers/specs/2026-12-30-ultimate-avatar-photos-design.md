# review-hub ultimate, stage 2 Design: custom avatar, photos in reviews

Status: approved by the owner on 2026-12-30.

## Intent

Stage 2 of the subscription (see `2026-12-29-review-hub-ultimate-design.md`). A subscriber looks the
way they want everywhere on the site and shows in a review the very frame the text is about.

## Goals

- A subscriber replaces the avatar with their own photo; everyone sees it wherever an author is shown.
- A subscriber puts up to 10 photos between the paragraphs of a review.
- The server checks the subscription, the owner of each photo and every limit.
- The owner can see complaints about reviews and remove any uploaded photo.

## Non-goals and anti-goals

- No photos in comments, no videos, no captions, no photo editor except the avatar crop.
- No avatar history, no animated avatars.
- No complaints about a profile, no ban of an account. A bad avatar is removed by the owner.
- The end of a subscription never removes a photo from a review.
- Uploads for tier lists and battles stay free and keep their rules.

## What people see

**Avatar.** A camera button on the avatar in one's own profile and a row in the settings open a window:
choose a photo, drag and zoom it in a square with a round guide, save. "Remove my photo" is there when
one is set. Without a subscription the camera button opens the Ultimate page.

**Editor.** A "Photo" button in the toolbar puts the chosen photo at the cursor as a block of its own.
A selected photo has two buttons, "Spoiler" and "Delete". The counter shows `Photos 2/10`. Without a
subscription the button explains that photos come with Ultimate and links to it.

**Review.** The photo is as wide as the text and keeps its proportions; space for it is reserved before it
loads. A spoiler photo is covered until pressed. A press on an open photo shows it on the whole screen.
A removed photo is replaced by the words "Photo unavailable".

## Decisions

| Question | Decision |
|---|---|
| Subscription ended, avatar | Hidden, not deleted: others and the owner see the Telegram photo or the letter. It returns after a payment, like frames |
| Subscription ended, review photos | Stay. Those already in the review can be kept, moved or deleted; new ones are refused |
| Draft with photos, published after the end | Allowed, like a long draft today |
| People who signed in by email | Have no photo today and get one only with Ultimate |
| Telegram sign-in | Never overwrites a custom avatar |
| A review of photos alone | Refused: a review needs text |

## Approaches

**Where photos stand** (the owner chose 1):

1. **Between paragraphs.** A photo is an `<img>` in the review text. No new tables: the draft and the public
   version already keep their own text. The text format changes in the server parser, the editor and
   the review page.
2. A gallery under the text. The text format stays, but the draft and the public version need photo lists
   of their own, and in a long review a photo is far from the words about it.

**How other people's screens get the avatar:**

1. **One SQL function `user_photo(users)` (proposed).** Every query that reads `u.photo_url` calls it
   instead: the custom avatar for a subscriber, otherwise the Telegram photo. One rule in one place.
2. A column in `author_cosmetics`. That view has no row for people without a gamification profile, and
   notifications and profiles do not join it.
3. Writing the avatar over `users.photo_url`. The next Telegram sign-in would overwrite it, and the end
   of a subscription would need a job.

## Server

### Avatar

- Migration: `users.avatar_image_id UUID NULL REFERENCES media_images (id) ON DELETE SET NULL` and the function
  `user_photo`. All reads of `photo_url` use it: feed, reviews, comments, lists, battles, search, social,
  users, notifications.
- `PUT /v1/profile/avatar` `{"imageId": "..."}`: own upload, square, at most 512 px and 100 KB. 403
  `ULTIMATE_REQUIRED` without a subscription. `DELETE /v1/profile/avatar` works for everyone.
- `GET /v1/profile` also tells whether a custom avatar is set, so that a former subscriber can remove it.
- `photoUrl` may now be a path such as `/storage/images/<id>.webp`, not only an `https` address.

### Photos in a review

- `parseBody` accepts one more tag, `img`, only between blocks and only with `src`, `width` and `height`. `src` must be
  the public address of an upload; anything else is refused as an invalid body, as now.
- The server takes the id from the address, attaches the images in the same transaction as the save (as
  battles do) and writes `src`, `width` and `height` from its own record. Values sent by the client are never stored.
- At most 10 photos. New reasons for the `body` field: `too_many_photos`, `photo_not_found`,
  `ultimate_required`.
- An id is **new** when neither the saved draft nor the public version of this review has it. Only new ids need
  a subscription.
- A photo is a spoiler when it stands between `||` marks, as text does. The spoiler flag in the feed
  then works unchanged. The marks alone do not count as text of a review.
- Photos are not counted as characters.

### Deleting files

- A photo that has left both versions of a review, the photos of a deleted review and a replaced or removed avatar are
  released: `attached_at` is cleared and a new `released_at` is set.
- The worker removes a released file 24 hours after the **release**, not after the upload. Otherwise "undo" in the
  editor, or another open tab, would bring back a photo whose file is gone.
- Right before removing a file the worker checks that no tier list, battle, avatar or review of the same person still
  uses it. One photo may stand in two reviews.

### Moderation

Today a review leaves publication by itself after complaints from 10 people. There is no way to read the
complaints, and an obscene photo must not wait for ten of them. New admin requests, protected like the rest:

- `GET /v1/admin/review-reports`: reviews with complaints, latest first: count, reasons, last date.
- `DELETE /v1/admin/media/images/:id`: deletes the file at once and marks the record `removed_at`. The avatar falls back; a
  review, tier list or battle shows a missing picture. The image can never be attached again.
  Browsers may show a copy for up to an hour (`max-age=3600`).

The log records the action and the id, never the content.

## Frontend

- `src/features/upload-media` does the upload. Photos for a review and an avatar are always redrawn before
  sending: a small JPEG goes unchanged today, loses its rotation mark on the server and may lie on its side. For the same reason a JPEG is always
  redrawn for tier lists and battles too.
- The avatar is cropped to 512 px in the browser, without a new library.
- Every parser of `photoUrl` accepts a storage path as well as `https`.
- `reviewHtml.ts` (works on the server too) and the sanitizer accept `img` only with a storage path. An unknown format is
  still shown as text, never as HTML.
- The installed `@tiptap/extension-image` gives the editor block. Pasted pictures are dropped, except
  those already in this review.
- `alt` is "Photo N, review of <title>". The full-screen view closes with Escape, the back gesture and a button, and
  returns the focus.
- The Ultimate page, both languages of the bot's terms and the invoice text list the avatar and the photos. The
  tested wording about 50,000 characters stays.

## Release

1. Frontend, first part: understands storage avatars and photos. Nothing visible changes.
2. Backend with the migration.
3. Frontend, second part: the buttons and the Ultimate page. They appear only when the server already works.
4. Check with a real subscriber: avatar, a review with a photo and a spoiler, removal by an admin request.

A tab opened before step 1 shows the markup of a photo as text until it is reloaded.

## Risks

- **Space.** A full review takes up to 3 MB, an avatar up to 100 KB: watch the free disk space.
- **Backups.** Photos exist only as files in `storage`, a database dump does not include them. Decided separately from
  this stage.
- **Obscene photos.** Until the owner reacts, a photo is visible. The hourly upload limit (120) and the paid
  subscription slow abuse down but do not prevent it.
- **Copyright.** Frames and posters belong to their owners; a complaint is answered with the admin removal.

## Checks

- Server: every limit and refusal above; someone else's photo; a photo kept after the subscription ends;
  release, undo within a day, cleanup; an image shared with a battle; a removed avatar; `photo_url` read nowhere past
  `user_photo`.
- Frontend: parser with foreign addresses, extra attributes and events on `img`; the same review on the server and in the
  browser; paste; spoiler; keyboard; the crop at 320 px; both themes.
