# Profanity filter Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A comment or a review with obscene words is refused with 422, and the author is told which word.

**Architecture:** A pure package `internal/pkg/profanity` finds the first obscene word of a text with a dictionary of root patterns. The domain of `reviews` and `lists` calls it next to the other rules of a text and returns the existing `FieldError` with a new reason and the word. HTTP mappers add the word to `details`.

**Tech Stack:** Go 1.27, `regexp` (linear time), `golang.org/x/text/unicode/norm` (already in `go.mod` as indirect, becomes direct at the same version). No new modules.

**Spec:** `docs/superpowers/specs/2026-12-31-profanity-filter-design.md`

## Global Constraints

- Reason is `profanity`; the detail is `word`: the first refused fragment as the author wrote it, at most 64 characters (runes).
- `word` never gets into `Error()` or a log.
- Refused: obscene Russian and Ukrainian roots, "сука", "мудак", "гондон", "пидор", "шлюха", "хули", "какого хера"; "fuck", "shit", "cunt", "bitch", "asshole"; short lists for es, fr, de, it, pl, pt, tr, zh, ja, ko.
- Passes: "блин", "чёрт", "хрен", "жопа", "дерьмо", "идиот", "ублюдок", "damn", "ass", "dick".
- Blocking an ordinary word is worse than missing a rare obscene one.
- Drafts are never checked. Already public texts are never touched.
- 50,000 characters are checked in under 50 ms.
- Code, comments and commits in English. Comments only where they add something.
- Work on branch `profanity-filter`, created from the current HEAD; one commit per task, files staged by path. Nothing is pushed without the owner's word: a push to `main` deploys.
- Do not touch or stage the deleted `docs/frontend-*.md`.
- Integration tests: `set -a && . ./.env && set +a && TEST_DATABASE_URL="postgres://${DB_USER}:${DB_PASSWORD}@localhost:5432/review_test?sslmode=disable" go test -race ./<package>`. Never print `.env`.

## Review Focus

1. An ordinary word that contains a root ("застрахуй", "себе", "страхуем", "Хулио", "херувим") → passes (Task 1).
2. An innocent foreign text that contains a listed fragment ("他妈妈" is "his mother", "タクソノミー" is "taxonomy") → passes (Task 1).
3. An obscene word in capitals, in quotes or between asterisks (`*хуйня*`) → refused, and `word` has no quotes or asterisks around it (Task 1).
4. 50,000 characters of nothing but asterisks, or of single letters with spaces → answered within the time limit (Task 1).
5. A refused publication → the draft and its revision stay, and the corrected text is published right after (Task 2).

## Files

| Path | Responsibility |
|---|---|
| `internal/pkg/profanity/profanity.go` | `Find`: normalization, words, unmasking |
| `internal/pkg/profanity/dictionary.go` | patterns and exceptions, nothing else |
| `internal/pkg/profanity/testdata/phrases.tsv` | 270 labelled phrases |
| `internal/modules/reviews/internal/domain/{body,comment,review}.go` | plain text of a body; the check of comments and publication |
| `internal/modules/lists/internal/domain/comment.go` | the check of comments on results |
| `internal/modules/{reviews,lists}/contract/errors.go` | `FieldError.Word` |
| `docs/frontend-profanity.md` | contract for the frontend |

---

### Task 1: The dictionary

**Files:**
- Create: `internal/pkg/profanity/{profanity.go,dictionary.go,profanity_test.go}`
- Move: `docs/superpowers/plans/2026-12-31-profanity-filter-phrases.tsv` → `internal/pkg/profanity/testdata/phrases.tsv`
- Modify: `go.mod` (`golang.org/x/text` becomes direct)

**Interfaces:**
- Produces: `func Find(text string) (word string, found bool)`

- [ ] **Step 1: Create the branch and commit the approved documents**

```bash
git switch -c profanity-filter
git add docs/superpowers/specs/2026-12-31-profanity-filter-design.md docs/superpowers/plans/2026-12-31-profanity-filter.md docs/superpowers/plans/2026-12-31-profanity-filter-phrases.tsv
git commit -m "docs: design and plan of the profanity filter"
mkdir -p internal/pkg/profanity/testdata
git mv docs/superpowers/plans/2026-12-31-profanity-filter-phrases.tsv internal/pkg/profanity/testdata/phrases.tsv
```

- [ ] **Step 2: Write the failing tests**

`TestPhrases` reads `testdata/phrases.tsv`: label, group and phrase, separated by tabs. `refuse` must be found, `pass`
must not. `miss` is obscene but allowed to slip through: the test logs it when it is found and never fails.
It also asserts 270 rows, so a broken file is noticed.

`TestFindReturnsOriginalWord`, exact results:

| Text | Word |
|---|---|
| `Ну и ХУЙНЯ!` | `ХУЙНЯ` |
| `Это «пиздец», да` | `пиздец` |
| `Вот *хуйня* какая` | `хуйня` |
| `Просто х*йня` | `х*йня` |
| `Пи3дец, а не фильм` | `Пи3дец` |
| `ну п.и.з.д.е.ц полный` | `п.и.з.д.е.ц` |
| `о х у е н н о` | `о х у е н н о` |
| `хуууууйня` | `хуууууйня` |
| `xyйня` (Latin x, y) | `xyйня` |
| `ху` + U+200B + `йня` | the same six characters, U+200B included |
| `f*ck this`, `fvck this`, `sh1t`, `a$$hole writer` | `f*ck`, `fvck`, `sh1t`, `a$$hole` |
| `这部电影真他妈垃圾` | `真他妈` |
| `хуй` + 100 times `я` + `ня` | the first 64 runes |

`TestCleanWords`, each must pass on its own: застрахуй, застрахуйте, подстрахуй, страхуем, психует, тихую, плохую,
сухую, глухую, себе, себя, тебе, небо, хлеб, хлебать, требует, потреблять, употребил, оскорбил, колебался, мебель,
стебель, лебедь, ребёнок, дебют, дебаты, погреб, гребля, учёба, рубль, рублях, грабли, сабля, дирижабль, корабля,
бляшка, блямба, хулиган, Хулио, херувим, Херсон, хутор, худой, похудел, художник, команда, мандарин, мандат, мудрый,
мудрец, пиджак, пицца, Пизанская, барсук, засуха, сукно, скипидар, ass, dick, Dickens, class, assassin, cockpit,
Scunthorpe, Fukuoka, shiitake, shitake, 他妈妈, 他妈妈的书, タクソノミー, 시발점.

`TestExceptionCoversOnlyItsWord`: `сучка на дереве` passes; `сучка на дереве, хуйня` returns `хуйня`;
`застрахуй эту хуйню` returns `хуйню`.

`TestWorstInputs`: `strings.Repeat("*", 50000)`, `strings.Repeat("х*", 25000)`, `strings.Repeat("а ", 25000)` and
invalid UTF-8 `"\xff\xfeтекст"` are not found and do not panic; together they take less than 2 s (loose on purpose,
CI runs with `-race`).

`BenchmarkFind50k`: a clean Russian text of 50,000 characters.

- [ ] **Step 3: Run them and see them fail**

Run: `go test ./internal/pkg/profanity/`
Expected: FAIL, `undefined: Find`

- [ ] **Step 4: Implement `Find` in `profanity.go`**

One pass, in this order:

1. Normalize by segments (`norm.NFKC`, `norm.Iter`), so that every resulting rune remembers the byte range of the
   original it came from. Drop `unicode.Cf` and `unicode.Mn`, lower the case, turn "ё" into "е" and "є" into "е".
2. Look for the Chinese, Japanese and Korean fragments in the whole result with `strings.Index`: these languages have
   no spaces.
3. Cut into words of letters, digits and `*@#$`. Trim `*@#$` at both ends. Skip words with fewer than two letters,
   except in step 4.
4. Three or more one-letter words in a row with exactly one space, dot, hyphen or underscore between them are one word.
5. Shorten a letter repeated three times or more to one.
6. A word with a Cyrillic letter: Latin look-alikes become Cyrillic (`a e o p c y x k m t b h i` → `а е о р с у х к м т в н и`,
   "і" → "и"), then the Cyrillic patterns. Any other word: the Latin patterns.
7. A word that matches an exception is skipped. The first word that matches a pattern is returned as the original
   bytes from its first to its last rune, cut to 64 runes.

Digits and mask characters are not expanded into variants, because the number of variants can be made huge.
Instead every pattern is widened once, when it is compiled:

```go
// masks lists what may stand in place of a letter.
var masks = map[rune]string{
	'а': "@*#", 'е': "3*#", 'и': "1*#", 'о': "0*#", 'у': "*#", 'ы': "*#", 'э': "*#", 'ю': "*#", 'я': "@*#",
	'б': "6", 'з': "3", 'ч': "4",
	'a': "@4*#", 'e': "3*#", 'i': "1*#", 'o': "0*#", 'u': "v*#", 's': "5$",
}

// widen lets every letter of a pattern match its masks too, inside and outside of [...].
func widen(pattern string) string {
	var out strings.Builder
	inClass := false
	for _, r := range pattern {
		switch {
		case r == '[' || r == ']':
			inClass = r == '['
			out.WriteRune(r)
		case masks[r] == "":
			out.WriteRune(r)
		case inClass:
			out.WriteString(string(r) + masks[r])
		default:
			out.WriteString("[" + string(r) + masks[r] + "]")
		}
	}
	return out.String()
}
```

Patterns therefore use only letters, `^ $ | ( ) ? :` and `[...]` without ranges or negation; a `?` after a letter stays
valid because the letter becomes one class. All patterns of one alphabet are joined into one expression.

- [ ] **Step 5: Fill `dictionary.go`**

Four values: `cyrillic`, `latin []string` (patterns), `fragments []string` (Chinese, Japanese, Korean) and
`exceptions []string` (words, or phrases such as `сучка на дереве`, compared after steps 1 to 6 without widening).

- Short roots ("ху", "еб", "бля", "муд", "манд") are anchored: `^`, an optional known prefix ("на", "по", "за", "о",
  "от", "вы", "до", "рас", "разъ", "долбо", ...), the root, then a listed continuation. Only roots that no ordinary word contains, such as "пизд",
  "долбоеб" and "fuck", match anywhere in a word.
- "сука" with its cases, "хули", "хера", "нахера" are whole words.
- Transliteration ("huinya", "blyat", "nahui", "pizdec", "suka") goes to `latin`.
- `fragments`: 真他妈, 他妈的, 操你, 傻逼, くそったれ, クソ映画, クソが, 씨발, 병신, 존나, 개새끼, 좆. Not 他妈, 妈的, クソ or 시발: ordinary
  words contain them. "他妈妈的书" must pass, so 他妈的 is searched as written.

- [ ] **Step 6: Run the tests and the benchmark**

Run: `go mod tidy && go test -race ./internal/pkg/profanity/ && go test -run '^$' -bench Find50k ./internal/pkg/profanity/`
Expected: PASS; at most 50,000,000 ns/op; `git diff go.mod go.sum` shows only `golang.org/x/text` moved to direct.

- [ ] **Step 7: Look for wrong refusals in real titles**

With a throwaway program outside the repository's tracked files, run `Find` over the titles of the local development
database, read only. Add every wrong refusal to `TestCleanWords` and fix the pattern or add an exception. If the
local database has no titles, say so in the report and go on.

- [ ] **Step 8: Commit**

```bash
git add internal/pkg/profanity go.mod go.sum
git commit -m "feat(profanity): find obscene words with a dictionary"
```

---

### Task 2: Reviews and their comments

**Files:**
- Modify: `internal/modules/reviews/contract/errors.go`, `internal/modules/reviews/internal/domain/{body.go,comment.go,review.go}`, `internal/modules/reviews/internal/delivery/http/reviews.go` (`mapReviewError`)
- Test: `internal/modules/reviews/internal/domain/{body_test.go,comment_test.go,review_test.go}`, `internal/modules/reviews/internal/delivery/http/reviews_test.go`, `internal/http/routes/comments_integration_test.go`

**Interfaces:**
- Consumes: `profanity.Find(text string) (string, bool)`
- Produces: `contract.FieldError.Word string`; `domain.ReasonProfanity = "profanity"`; `func plainText(body string) string` in `body.go`

- [ ] **Step 1: Write the failing domain tests**

- `TestPlainText`: `<p>х<b>у</b>й</p>` → contains `хуй`; `<p>||ху||й</p>` → contains `хуй`; `<p>ху</p><p>й</p>`, `ху<br>й` and
  `<ul><li>ху</li><li>й</li></ul>` → do not contain `хуй`; `<p>a &amp; b</p>` → contains `a & b`.
- `TestNewCommentValidation` gets `{"obscene", "ну и хуйня", false}`. A new `TestCommentProfanity` checks `NewComment` and `Edit` with
  `Ну и Хуйня`: `Field == "body"`, `Reason == ReasonProfanity`, `Word == "Хуйня"`; after the refused edit `Body` and `EditedAt` are as before.
- `TestOldObsceneComment`: a `Comment` built by hand with an obscene `Body`, edited with the same text → `changed == false`, no error.
- `TestPublishProfanity`:
  - an obscene title → `title`/`profanity`; an obscene body → `body`/`profanity` with the word; both → `title` first;
  - `NewReview` and `SaveDraft` accept the same texts;
  - after a refusal `Status`, `Revision`, `PublishedRevision` and `PublicBody` are unchanged; `SaveDraft` with a clean text and then `Publish` succeed;
  - a published review built by hand with an obscene body and `PublishedRevision == Revision` → `Publish` returns `false, nil`.

- [ ] **Step 2: Run them and see them fail**

Run: `go test ./internal/modules/reviews/...`
Expected: FAIL to compile, `undefined: plainText` and `ReasonProfanity`

- [ ] **Step 3: Implement**

- `FieldError` gets `Word string`: "the refused fragment of the author's own text, only for the answer to the author; never part of Error". Correct the type's comment, which now says all parts are fixed tokens.
- `plainText` walks the body with the same tokenizer as `parseBody`: text is unescaped, `p br ul ol li blockquote pre h3 img` become a newline, other tags become nothing, then `||` is removed.
- `NewComment`: check after `cleanCommentBody`. `Edit`: check after the "same text" return.
- `Publish`: after the "required" checks and before any field changes, first `Title`, then `plainText(Body)`.
- `mapReviewError`: `details["word"]` when `Word` is not empty.

- [ ] **Step 4: Add the mapper and route tests**

- `reviews_test.go`: a `FieldError` with a word gives `details["word"]`; without one the key is absent; `Error()` does not contain the word.
- `TestCommentsIntegration`, new subtest `profanity`: `POST` and `PATCH` of a comment and `POST /reviews/:id/publish` with an obscene
  text → 422 with `"field":"body"`, `"reason":"profanity"` and the word. The number of comments and of outbox rows, the comment's `body` and the review's
  `status` are the same before and after. `PUT /reviews/:id/draft` with the same text → 200.

- [ ] **Step 5: Run everything of this task**

Run: `go test -race ./internal/modules/reviews/...` and, with the command from Global Constraints, `./internal/http/routes -run TestCommentsIntegration -v`
Expected: PASS, and `TestCommentsIntegration` is not skipped

- [ ] **Step 6: Commit**

```bash
git add internal/modules/reviews internal/http/routes/comments_integration_test.go
git commit -m "feat(reviews): refuse obscene words in comments and publications"
```

---

### Task 3: Comments on tier list results

**Files:**
- Modify: `internal/modules/lists/contract/errors.go`, `internal/modules/lists/internal/domain/comment.go`, `internal/modules/lists/internal/delivery/http/handler.go` (`mapError`)
- Test: `internal/modules/lists/internal/domain/comment_test.go`, `internal/modules/lists/internal/delivery/http/handler_test.go`, `internal/http/routes/lists_integration_test.go`

**Interfaces:**
- Consumes: `profanity.Find(text string) (string, bool)`
- Produces: `contract.FieldError.Word string`; `contract.ReasonProfanity = "profanity"`

- [ ] **Step 1: Write the failing tests**

- `TestCommentProfanity`: `NewComment` and `Edit` with `Ну и Хуйня` → `Field == "body"`, `Index == -1`, `Reason == contract.ReasonProfanity`,
  `Word == "Хуйня"`; the refused edit leaves the comment as it was; an old obscene comment edited with the same text → `false, nil`.
- `handler_test.go`: the word is in `details`; the key is absent without a word; there is no `index`.
- `TestListsHTTPIntegration`, after bob's result is published: `POST` and `PATCH` of a comment with an obscene text → 422 with
  `"field":"body"`, `"reason":"profanity"` and the word; the number of comments and the edited comment's `body` do not change.

- [ ] **Step 2: Run them and see them fail**

Run: `go test ./internal/modules/lists/...`
Expected: FAIL to compile, `undefined: contract.ReasonProfanity`

- [ ] **Step 3: Implement**

The same places as in Task 2: `Word` in `FieldError` with the corrected comment, the check in `NewComment` after the
"required" rule and in `Edit` after the "same text" return, the word in `mapError`. Titles and descriptions of lists stay unchecked.

- [ ] **Step 4: Run the tests**

Run: `go test -race ./internal/modules/lists/...` and, with the command from Global Constraints, `./internal/http/routes -run TestListsHTTPIntegration -v`
Expected: PASS, not skipped

- [ ] **Step 5: Commit**

```bash
git add internal/modules/lists internal/http/routes/lists_integration_test.go
git commit -m "feat(lists): refuse obscene words in comments"
```

---

### Task 4: Frontend contract and the full check

**Files:**
- Create: `docs/frontend-profanity.md` (in Russian, like the other frontend documents)

- [ ] **Step 1: Write the document**

- The five routes: `POST /v1/reviews/:id/comments`, `PATCH /v1/reviews/:id/comments/:commentId`, `POST /v1/reviews/:id/publish`,
  `POST /v1/list-results/:id/comments`, `PATCH /v1/list-results/:id/comments/:commentId`.
- The answer from the spec, copied from a real response of the route tests. Recognize it by `details.reason`, not by `message`.
- `field` is `body` or `title`; `title` only for a review. `word` is shown as plain text, never as HTML.
- The typed text must stay in the form. Drafts are saved with such words; only the publication is refused.
- Texts: «Уберите мат: «{word}»» and "Please remove the obscene word: “{word}”".

- [ ] **Step 2: Run the checks of CI and the integration tests**

Run in parallel: `test -z "$(gofmt -l cmd internal migrations)"`, `go vet ./...`, and `go test -race ./...` with `TEST_DATABASE_URL` set as in Global Constraints.
Expected: all pass. A failure that also happens on the commit before Task 1 is reported, not fixed here.

- [ ] **Step 3: Commit**

```bash
git add docs/frontend-profanity.md
git commit -m "docs: tell the frontend about refused obscene words"
```
