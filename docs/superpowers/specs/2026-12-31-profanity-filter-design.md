# Profanity filter Design

Status: approved by the owner on 2026-12-31.

## Intent

A comment or a review with obscene words is refused before it is saved, and the author sees why.
Assumed reason (not yet confirmed by the owner): keep public texts clean without manual moderation.

## Goals

- Refuse obscene words in Russian, Ukrainian and English, including common masking.
- Refuse the best-known obscene words of a few other languages.
- Tell the author which word was refused, so that it can be found in a long review.
- No new container, network call or setting.

## Non-goals and anti-goals

- Not a toxicity filter: rude or dark texts without obscene words pass.
- No promise to cover every language or every way of masking.
- No check of texts that are already public, and no check of tier list titles, battles or profiles.
- No admin page for the dictionary: it changes with the code.
- Blocking ordinary words is worse than missing a rare obscene one.

## Approaches

Compared on 2026-12-31. The numbers are for 112 phrases written after the dictionary prototype.

| Approach | ru + en + masked, caught of 40 | Other languages, caught of 20 | Clean texts refused, of 52 | Cost |
|---|---|---|---|---|
| **1. Dictionary (chosen by the owner)** | 30 | 7 | 3 | Almost none |
| 2. Dictionary and `multilingual-toxicity-small` | 33 | 15 | 4 | A container with about 390 MB, 8 s for 50,000 characters |
| 3. A model alone | 15 or 34 | 12 | 3 or 13 | 390-415 MB |

The phrases are the author's own and few, so the numbers are rough. A model can be added later behind
the same function if obscene words of other languages become a problem.

## What is checked

| Text | When | Fields |
|---|---|---|
| Comment on a review | Create; edit when the text changed | `body` |
| Comment on a tier list result | Create; edit when the text changed | `body` |
| Review | First publication and update of the publication | `title`, `body` |

- **Drafts are not checked.** They are saved automatically while the author types.
- Repeating the publication of the already public revision stays a no-op.
- An old public review stays public. Its next update has to be clean.

## What counts as obscene

- **Refused:** Russian and Ukrainian obscene roots with their derivatives, also in praise; "сука", "мудак",
  "гондон", "пидор", "шлюха", "хули", "какого хера"; English "fuck", "shit", "cunt", "bitch", "asshole" and
  derivatives; a short list for Spanish, French, German, Italian, Polish, Portuguese, Turkish, Chinese,
  Japanese and Korean.
- **Passes:** "блин", "чёрт", "хрен", "жопа", "дерьмо", "идиот", "ублюдок", "damn", "ass", "dick".

## The answer

422, nothing is saved:

```json
{ "error": { "code": "VALIDATION_ERROR", "message": "invalid review",
  "details": { "field": "body", "reason": "profanity", "word": "..." } } }
```

`message` stays as it is today for each route. `word` is the first refused fragment as the author wrote it, at most
64 characters. Today the details hold fixed tokens only and never the input, so `word` is a deliberate exception:
it goes only to the author, as JSON, and is never part of the error text or the log. The frontend must show it as
plain text.

## Server

- New package `internal/pkg/profanity` with one function, `Find(text string) (word string, found bool)`. It is pure:
  no I/O, no state, patterns compiled once. The dictionary is a Go file in the package.
- The domain calls it, next to the other rules of a text: `NewComment` and `Comment.Edit` in `reviews` and `lists`,
  `Review.Publish` in `reviews`. Both modules get the reason `profanity` and the optional word in `FieldError`.
- **Review text.** Tags are dropped first. Inline tags and spoiler marks (`||`) join their neighbours, so a word
  split by `<b>` is still found; block tags and `<br>` separate words.
- **Unmasking,** on a copy of the text: Unicode normalization (`golang.org/x/text`, already an indirect dependency), zero-width characters removed, lower case, "ё" as "е",
  look-alike Latin letters and digits inside Cyrillic words, `*`, `@`, `#` and `$` in place of a letter, letters
  separated by spaces, dots, hyphens or underscores, letters repeated three times or more.
- **Exceptions.** Clean words that contain a root ("застрахуй", "оскорблять", "сучка на дереве", "shitake") are a
  list of their own. An exception covers only its word, never the rest of the text.
- Go regular expressions take linear time, so no input can make a pattern hang. They have no lookahead and an
  ASCII-only `\b`, so words are cut by Unicode letters in code.

## Known limits

- New masking and rare words get through until the dictionary is extended.
- A masked first letter (`$hit`, `*баный`, `3бать`) gets through: "3балла" and "*билет" would be refused otherwise.
  For the same reason `#` does not stand for "е", and a word with two digits in a row is a number.
- "Хера", "Fick" and "Nique" are names; they are refused only in phrases such as "какого хера".
- "Сучки" and "суки" are refused also as branches and as the name Suki, except in listed phrases.
- A title that is itself obscene, such as "Сука любовь", cannot be named in a review without an exception.

## Testing

- Table tests with all 270 phrases of the comparison: every clean phrase passes; every phrase that is allowed to
  slip through is listed by name.
- Unmasking: each trick alone, and words split by inline tags, block tags and spoiler marks.
- Domain: comments on create and on edit, an unchanged edit, a review on first publication and on update, a draft
  with an obscene word is saved.
- HTTP: 422 with `field`, `reason` and `word` for all five routes, and nothing is written to the database.
- A benchmark on 50,000 characters; the target is under 50 ms.

## For the frontend

A new `docs/frontend-profanity.md`: the routes, the answer above and suggested texts in Russian and English.

## Left to the builder

The exact patterns, the layout of the dictionary file and the order of the unmasking steps.
