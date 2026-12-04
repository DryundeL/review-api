# Каталог: 14 таблиц и полиморфная связь — план реализации

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Разнести `media_objects` по 14 таблицам (по одной на тип) и перевести все ссылки на произведение в БД и API на пару `(type, id)`.

**Architecture:** Одна goose-миграция переносит данные и ставит полиморфные колонки `reviewable_type`/`reviewable_id` с триггерной целостностью. Read-only view `catalog_items` (UNION ALL 14 таблиц) обслуживает JOIN из других модулей. Значение-ключ `catalogcontract.Key{Type, ID}` проходит через все слои вместо одиночного UUID.

**Tech Stack:** Go 1.27, echo v4, pgx v5, goose v3, PostgreSQL 17.

**Spec:** `docs/superpowers/specs/2026-12-05-catalog-tables-per-type-design.md`

## Global Constraints

- Коды типов и таблицы (единственный источник — Task 1 и Task 3): `manga→manga, manhwa→manhwa, manhua→manhua, light_novel→light_novels, comic→comics, book→books, series→series, movie→movies, dorama→doramas, anime_series→anime_series, anime_movie→anime_movies, cartoon_series→cartoon_series, cartoon_movie→cartoon_movies, game→games`.
- Имя таблицы никогда не берётся из ввода: только из константной карты после проверки кода.
- Произведение ищется только по паре `(type, id)`; запросов «по одному UUID» не остаётся.
- `(external_source, external_id)` уникален внутри своей таблицы.
- Целостность как сейчас: ссылка на несуществующее произведение — ошибка; удаление произведения с обзорами — ошибка; удаление произведения обнуляет ссылки в списках.
- Локаль `en`: `title` произведения в ответах = `original_title`, если не пусто, иначе `title` (`i18n.Pick(locale, title, originalTitle)`). Снимки названий в элементах списков не трогать.
- `POST /admin/review-types` удаляется; `PATCH` остаётся.
- API-поля: `mediaObjectType` + `mediaObjectId`; пути `/media-objects/:type/:id`, `/media-objects/:type/:id/top-reviews`.
- Ответы с ошибками — существующий формат `httperr`; неизвестный тип в пути — 404 `NOT_FOUND`, в теле/query — 422 `VALIDATION_ERROR` с `field: "mediaObjectType"`.
- Промежуточные коммиты (Task 2–5) ломают сборку или интеграционные тесты других модулей: весь набор зелёный только после Task 6. Push в `main` запускает деплой, поэтому коммиты остаются локальными, push один раз после Task 7 и полного прогона `go test -race -count=1 ./...`.
- Интеграционные тесты: `set -a && . ./.env && set +a && TEST_DATABASE_URL="postgres://${DB_USER}:${DB_PASSWORD}@localhost:5432/review_test?sslmode=disable" go test -race -count=1 <pkg>` (контейнер `postgres` должен быть запущен: `docker start postgres`).

## Review Focus

1. Неизвестный или мусорный тип (`/media-objects/Foo/…`, `mediaObjectType=../x`) → 404/422, никогда 500 и никогда SQL с этим текстом. Тесты: Task 3 (HTTP), Task 4 (HTTP).
2. Существующий UUID под чужим типом (`movie` + id манги) → 404, а не «найдено». Тесты: Task 3 (repo), Task 4 (создание обзора → 422/404).
3. Гонка «удаление произведения ↔ вставка обзора»: после коммита не остаётся висячей ссылки. Тест: Task 2.
4. Смешанный шаблон списка: два элемента с одинаковым UUID, но разными типами — это разные произведения, дубля нет; одинаковая пара — дубль. Тест: Task 6 (domain).
5. Поиск без типа по 14 таблицам соблюдает `limit` и порядок `created_at DESC` по всем таблицам сразу. Тест: Task 3 (repo integration).

---

### Task 1: Ключ произведения в контракте каталога

**Files:**
- Create: `internal/modules/catalog/contract/key.go`
- Test: `internal/modules/catalog/contract/key_test.go`

**Interfaces:**
- Produces:
  - `type Key struct { Type string; ID uuid.UUID }`
  - `func Types() []string` — 14 кодов в порядке таблицы Global Constraints (копия, не общий слайс).
  - `func IsType(code string) bool`
  - `func ParseKey(typeCode, id string) (Key, error)` — `ErrInvalid`-совместимые ошибки: `FieldError{Field: "mediaObjectType", Index: -1}` для неизвестного кода, `FieldError{Field: "mediaObjectId", Index: -1}` для невалидного/нулевого UUID. Пробелы по краям обрезаются.
  - `func (k Key) IsZero() bool`
  - `MediaObjectRef` получает поле `OriginalTitle string`.

- [ ] **Step 1: Тесты** `TestParseKey`: `("movie", <uuid>)` → ok; `("Movie", …)`, `("unknown", …)`, `("", …)`, `("../x", …)` → поле `mediaObjectType`; `("movie", "bad")`, `("movie", uuid.Nil.String())` → поле `mediaObjectId`. `TestTypesIsCopy`: изменение результата `Types()` не меняет следующий вызов; `len == 14`.
- [ ] **Step 2:** `go test ./internal/modules/catalog/contract/` → FAIL (не определено).
- [ ] **Step 3:** Реализация в `key.go`.
- [ ] **Step 4:** `go test ./internal/modules/catalog/contract/` → PASS.
- [ ] **Step 5:** Commit `feat(catalog): add media object key (type + id)`.

### Task 2: Миграция 00038 — таблицы по типам, полиморфные ссылки, триггеры

**Files:**
- Create: `migrations/00038_catalog_tables_per_type.sql`
- Create: `internal/platform/database/catalog_split_integration_test.go` (пакет `database_test`, использует `TEST_DATABASE_URL`, как остальные интеграционные тесты; пропуск, если переменная пуста — по образцу существующих)
- Modify: `internal/modules/lists/internal/infrastructure/write/schema_integration_test.go` (вставки в `media_objects` → в таблицы типов; `MigrateDownTo(ctx, pool, 36)` перед проверкой отката mixed-шаблонов остаётся)

**Interfaces:**
- Produces (имена, на которые опираются Task 3–6):
  - 14 таблиц из Global Constraints; колонки: `id UUID PK, title, original_title, info JSON NOT NULL, poster_url, external_source, external_id, created_by UUID NULL REFERENCES users(id), created_at, updated_at`; CHECK-и как в `media_objects` (00005, 00006, 00020); индексы `<table>_created_at_idx (created_at DESC)`, `<table>_external_uidx (external_source, external_id) WHERE external_source IS NOT NULL`.
  - View `catalog_items(type, id, title, original_title, info, poster_url, external_source, external_id, created_by, created_at)`.
  - `reviews.reviewable_type TEXT NOT NULL REFERENCES review_types(code)`, `reviews.reviewable_id UUID NOT NULL`; уникальный `reviews_author_reviewable_uidx (author_id, reviewable_type, reviewable_id)`; индексы `reviews_reviewable_created_idx (reviewable_type, reviewable_id, created_at DESC)`, `reviews_reviewable_likes_idx (reviewable_type, reviewable_id, likes_count DESC, created_at DESC, id DESC) WHERE status = 'published'`.
  - `list_template_items` и `list_template_version_items`: `reviewable_type TEXT NULL REFERENCES review_types(code)`, `reviewable_id UUID NULL`, CHECK `<table>_reviewable_pair_chk` (оба NULL или оба NOT NULL); `list_template_items_reviewable_uidx (template_id, reviewable_type, reviewable_id) WHERE reviewable_id IS NOT NULL`.
  - Ошибки триггеров: `SQLSTATE 23503` с `CONSTRAINT`: `reviews_reviewable_fkey`, `list_template_items_reviewable_fkey`, `list_template_version_items_reviewable_fkey` (ссылка на несуществующее), `catalog_item_reviews_fkey` (удаление произведения с обзорами). Смена `id` в таблице каталога — `SQLSTATE 23514`, `CONSTRAINT <table>_id_immutable`.

Порядок в Up (одна транзакция goose): (1) `DO`-блок: если в `review_types` есть код вне 14 — `RAISE EXCEPTION 'unknown review type %: add its table to the migration'`; (2) 14 `CREATE TABLE` + `INSERT … SELECT … FROM media_objects WHERE type = '<code>'`; (3) колонки пары, заполнение из `media_objects`, `SET NOT NULL` для `reviews`, удаление старых FK/индексов/колонок `media_object_id`; (4) функция `catalog_item_lock(p_type text, p_id uuid) RETURNS boolean` — `CASE p_type` со статическим `PERFORM 1 FROM <table> WHERE id = p_id FOR KEY SHARE` на каждую ветку, `RETURN FOUND`, неизвестный тип → `false`; (5) триггеры на трёх ссылающихся таблицах (`BEFORE INSERT OR UPDATE OF reviewable_type, reviewable_id`, вызывают функцию, если пара не NULL); на каждой из 14 таблиц `BEFORE DELETE` (обзоры есть → ошибка), `AFTER DELETE` (обнулить пару в двух таблицах списков), `BEFORE UPDATE OF id` (запрет); (6) view; (7) `DROP TABLE media_objects`.

Down: проверки дублей между таблицами (`id`; `(external_source, external_id)`) → `RAISE EXCEPTION 'catalog rollback: duplicate % across type tables'`; затем пересборка `media_objects` из view, восстановление колонок `media_object_id`, FK (`reviews_media_object_id_fkey`, `list_template_items_media_object_id_fkey`, …`ON DELETE SET NULL`), индексов из 00032/00034/00020, удаление триггеров, функции, view и 14 таблиц.

- [ ] **Step 1: Тесты** (`catalog_split_integration_test.go`), каждый на чистой схеме (`MigrateDownTo(…, 37)`, сиды, `MigrateUp`):
  - `TestCatalogSplitMovesData`: 2 строки `movie` + 1 `manga` в `media_objects` → после Up по 2/1 строки в `movies`/`manga` с теми же `id`, `title`, `original_title`, `info`, `external_*`; обзор на фильм имеет `reviewable_type='movie'`, `reviewable_id=<id>`; элемент шаблона списка — тоже.
  - `TestCatalogSplitRejectsUnknownType`: `INSERT INTO review_types (code,label,sort_order) VALUES ('opera','Опера',999)` до Up → Up возвращает ошибку с `unknown review type opera`; `media_objects` существует.
  - `TestReviewableIntegrity`: вставка обзора с `('movie', <id манги>)` → pgerr `23503`, constraint `reviews_reviewable_fkey`; `DELETE FROM movies` при наличии обзора → `23503`, `catalog_item_reviews_fkey`; удаление фильма без обзоров обнуляет пару в `list_template_items` и `list_template_version_items`; `UPDATE movies SET id = …` → `23514`.
  - `TestReviewableDeleteRace`: tx1 вставляет обзор на фильм (не коммитит); tx2 `DELETE FROM movies WHERE id=…` блокируется; tx1 commit → tx2 получает `23503`. (Таймаут 5 с через `context.WithTimeout`.)
  - `TestCatalogSplitExternalIDPerTable`: одинаковые `(external_source, external_id)` в `manga` и `manhwa` — ok; повтор в `manga` — `23505`.
  - `TestCatalogSplitDownUp`: Up → Down → Up без ошибок, данные на месте; после вставки одинакового `external` в две таблицы Down → ошибка `duplicate`.
- [ ] **Step 2:** запустить пакет с `TEST_DATABASE_URL` → FAIL (нет миграции).
- [ ] **Step 3:** Написать `00038_catalog_tables_per_type.sql`.
- [ ] **Step 4:** `go test -race -count=1 ./internal/platform/database/ ./internal/modules/lists/internal/infrastructure/write/ -run 'Catalog|Reviewable|Schema'` → PASS. Остальные интеграционные тесты модулей падают до Task 3–6 — ожидаемо.
- [ ] **Step 5:** Commit `feat(db): split media_objects into per-type tables with polymorphic references`.

### Task 3: Модуль каталога на 14 таблицах

**Files:**
- Create: `internal/modules/catalog/internal/infrastructure/tables.go` (карта `code → table`, `func table(code string) (string, bool)`)
- Modify: `internal/modules/catalog/internal/application/ports/repository.go`, `.../application/query/media_objects.go`, `.../application/command/import_media_objects.go`, `.../infrastructure/read/repository.go`, `.../infrastructure/write/repository.go`, `.../infrastructure/outbox/publisher.go`, `.../delivery/http/handler.go`, `.../delivery/http/routes.go`, `internal/modules/catalog/module.go`
- Test: `.../infrastructure/read/repository_integration_test.go`, `.../delivery/http/handler_test.go`, `.../application/command/import_media_objects_test.go`, `.../infrastructure/tables_test.go`

**Interfaces:**
- Consumes: `contract.Key`, `contract.ParseKey`, `contract.Types` (Task 1); таблицы и view (Task 2).
- Produces:
  - `ports.Reader.Get(ctx, key contract.Key) (MediaObject, error)`; `Search(ctx, query, typeCode string, limit int)` без изменения сигнатуры.
  - `query.GetMediaObjectHandler.Handle(ctx, key contract.Key)`.
  - `Module.MediaObjectRef(ctx, key contract.Key) (contract.MediaObjectRef, error)` — заполняет `OriginalTitle`.
  - Маршрут `GET /media-objects/:type/:id`.
  - Событие `media_object.created`: payload получает `"mediaObjectType"`.

Решения: `tables_test.go` проверяет, что ключи карты в точности равны `contract.Types()`. Search без типа — `SELECT … FROM catalog_items WHERE … ORDER BY created_at DESC LIMIT $n`; с типом — запрос к таблице из карты (`fmt.Sprintf` только с именем из карты). Write `Save` — `INSERT INTO <table>`; ошибка уникальности `<table>_external_uidx` → существующая ошибка поля `external`. HTTP: ответы `itemResponse` используют `i18n.Pick(locale, Title, OriginalTitle)` для `title`, `originalTitle` отдаётся как есть.

- [ ] **Step 1: Тесты:** repo integration — `TestGetByKey` (верный ключ → объект; тот же id под другим типом → `ErrNotFound`); `TestSearchAllTypesOrderAndLimit` (3 таблицы, разные `created_at`, `limit=2` → два самых новых из разных таблиц); `TestSaveExternalPerType`. HTTP — `GET /media-objects/movie/<id>` → 200; `/media-objects/Foo/<id>` и `/media-objects/movie/bad` → 404; `Accept-Language`/контекст `en` → `title == originalTitle`, пустой `originalTitle` → русский `title`. Import — смешанный батч `movie`+`manga` сохраняется в две таблицы, событие содержит `mediaObjectType`.
- [ ] **Step 2:** `go test ./internal/modules/catalog/...` (с БД) → FAIL.
- [ ] **Step 3:** Реализация по Interfaces.
- [ ] **Step 4:** `go test -race -count=1 ./internal/modules/catalog/...` → PASS; `go build ./...` падает только в модулях Task 4–6 из‑за сигнатуры `MediaObjectRef` — допустимо до их завершения, но `go vet ./internal/modules/catalog/...` чист.
- [ ] **Step 5:** Commit `feat(catalog): store media objects per type and address them by type+id`.

### Task 4: Обзоры на полиморфной ссылке

**Files:**
- Modify: `internal/modules/reviews/internal/domain/review.go`, `.../application/ports/repository.go`, `.../application/command/create_review.go`, `.../application/command/publish_review.go`, `.../application/command/create_report.go`, `.../application/query/reviews.go`, `.../infrastructure/read/reviews.go`, `.../infrastructure/write/reviews.go`, `.../delivery/http/reviews.go`, `.../delivery/http/routes.go`, `.../delivery/http/handler.go`, `internal/modules/reviews/module.go`
- Delete: `.../application/command/create_type.go` (`CreateTypeHandler`, `toType` переносится в `update_type.go`), `Writer.Create`, `Writer.NextSort`, тесты создания типа в `create_type_test.go` (тест `TestUpdateTypeRequiresAField` переносится в `update_type_test.go`)
- Test: `.../delivery/http/reviews_test.go`, `.../delivery/http/top_reviews_test.go`, `.../infrastructure/write/editor_integration_test.go`, `.../infrastructure/read/top_reviews_integration_test.go`

**Interfaces:**
- Consumes: `catalogcontract.Key`, `ParseKey` (Task 1); `reviews.reviewable_*`, `catalog_items`, имена ошибок (Task 2).
- Produces:
  - `domain.Review.MediaObject catalogcontract.Key` вместо `MediaObjectID`.
  - `ports.MediaObjectRef` получает `OriginalTitle string`.
  - `CreateReviewHandler.Handle(ctx, authorID uuid.UUID, media catalogcontract.Key, draft domain.Draft)`; `ListReviewsHandler.Handle(ctx, media catalogcontract.Key, viewerID uuid.UUID, limit int)`; `TopByMedia(ctx, media catalogcontract.Key, viewerID)`; `EditorReviewHandler.ByMedia(ctx, authorID uuid.UUID, media catalogcontract.Key)`.
  - HTTP: тело создания `{mediaObjectType, mediaObjectId, …}`; `?mediaObjectType=&mediaObjectId=` во всех местах, где сейчас `mediaObjectId`; маршрут `GET /media-objects/:type/:id/top-reviews`; ответы `mediaObject.title` локализованы через `i18n.Pick`.
  - Payload жалобы: `mediaObjectType` рядом с `mediaObjectId`. `review.published` — без изменений (`mediaType` уже есть; берётся из `Key.Type`, а не запросом к каталогу).
  - Маппинг ошибок записи: constraint `reviews_reviewable_fkey` → тот же ответ, что сейчас для `reviews_media_object_id_fkey`.

Решения: ошибка `catalogcontract.ParseKey` (catalog `FieldError`) переводится в reviews `FieldError` с тем же `Field` → 422. Все `JOIN media_objects mo ON mo.id = r.media_object_id` → `JOIN catalog_items mo ON mo.type = r.reviewable_type AND mo.id = r.reviewable_id`; проверка существования (`read/reviews.go:85`) → `catalog_items WHERE type=$1 AND id=$2`; `SELECT type FROM media_objects` в write больше не нужен (тип есть в ключе). `ON CONFLICT (author_id, reviewable_type, reviewable_id)`.

- [ ] **Step 1: Тесты:** HTTP — создание с `mediaObjectType=Foo` → 422 `field=mediaObjectType`; без `mediaObjectType` → 422; `GET /media-objects/foo/<id>/top-reviews` → 404; `en` → `mediaObject.title` из `originalTitle`. Integration — создание обзора на `('movie', <id манги>)` → ошибка «произведение не найдено» (как сейчас для несуществующего id), повторное создание на ту же пару возвращает существующий черновик (`ON CONFLICT`); top-reviews фильтрует по паре; `POST /admin/review-types` → 405/404.
- [ ] **Step 2:** запуск → FAIL.
- [ ] **Step 3:** Реализация.
- [ ] **Step 4:** `go test -race -count=1 ./internal/modules/reviews/...` (с БД) → PASS.
- [ ] **Step 5:** Commit `feat(reviews): reference media objects by type+id; drop admin type creation`.

### Task 5: Лента и поиск

**Files:**
- Modify: `internal/modules/feed/internal/infrastructure/read/repository.go`, `internal/modules/feed/internal/delivery/http/handler.go`, `internal/modules/search/internal/infrastructure/read/repository.go`, `internal/modules/search/internal/application/ports/search.go`, `internal/modules/search/internal/delivery/http/handler.go`
- Test: `internal/modules/feed/internal/delivery/http/cosmetics_test.go` (или новый `title_locale_test.go` рядом), `internal/modules/search/internal/application/query/search_test.go`

**Interfaces:**
- Consumes: `catalog_items`, `reviews.reviewable_*` (Task 2).
- Produces: строки ленты и поиска несут `OriginalTitle` произведения; JSON `mediaObject.title` локализован. `SearchMedia` ищет через `catalog_items` и возвращает `type` у каждого результата. `TopTypes` считает `COUNT(r.id)` по `reviews.reviewable_type = rt.code AND r.status='published'` без join к каталогу.

- [ ] **Step 1: Тесты:** unit на маппер JSON ленты/поиска: `en` + `OriginalTitle` → `title` английский; пустой — русский. Integration: `routes/feed_lists_integration_test.go`, `routes/privacy_integration_test.go` переведены на вставки в таблицы типов.
- [ ] **Step 2:** FAIL.
- [ ] **Step 3:** Реализация.
- [ ] **Step 4:** `go test -race -count=1 ./internal/modules/feed/... ./internal/modules/search/... ./internal/http/routes/...` (с БД) → PASS.
- [ ] **Step 5:** Commit `feat(feed,search): read media objects through catalog_items`.

### Task 6: Списки

**Files:**
- Modify: `internal/modules/lists/internal/domain/template.go`, `.../application/ports/ports.go`, `.../application/command/save_template.go`, `.../application/command/template_state.go`, `.../infrastructure/read/results.go`, `.../infrastructure/read/templates.go`, `.../infrastructure/write/results.go`, `.../infrastructure/write/templates.go`, `.../delivery/http/templates.go`, `.../delivery/http/json.go`, `internal/modules/lists/module.go`
- Test: `.../domain/template_test.go`, `.../application/command/template_test.go`, `.../infrastructure/write/templates_integration_test.go`, `.../infrastructure/write/results_integration_test.go`, `internal/http/routes/lists_integration_test.go`

**Interfaces:**
- Consumes: `catalogcontract.Key` (Task 1); `Module.MediaObjectRef(ctx, Key)` (Task 3); колонки и ошибки (Task 2).
- Produces: `domain.Item.MediaObject *catalogcontract.Key`; `command.ItemInput.MediaObject *catalogcontract.Key`; `ports.CatalogLookup.Work(ctx, key catalogcontract.Key) (CatalogWork, error)`; карты `works` ключуются `catalogcontract.Key`; HTTP-элемент шаблона принимает и отдаёт `mediaObjectType` + `mediaObjectId` (оба или ни одного; одно без другого → 422 `items.mediaObjectType`/`items.mediaObjectId`). Ошибки полей валидации остаются под `items.mediaObjectId`, неизвестный тип — `items.mediaObjectType`. `MediaType` в ответах берётся из `reviewable_type`, join к каталогу для него не нужен. Ошибка `ParseKey` переводится в lists `FieldAt("items.<field>", i, ReasonInvalid)`.

- [ ] **Step 1: Тесты:** domain — одинаковый UUID с разными типами в одном шаблоне — не дубль; одинаковая пара — `ReasonDuplicate`. Command — тип элемента не совпал с типом шаблона (не mixed) → `ReasonMismatch` (как сейчас). Integration — публикация версии копирует пару в `list_template_version_items`; удаление произведения обнуляет пару и сохраняет снимок `title`/`image_url`. HTTP — элемент только с `mediaObjectId` → 422.
- [ ] **Step 2:** FAIL.
- [ ] **Step 3:** Реализация.
- [ ] **Step 4:** `go build ./... && go vet ./...`; `go test -race -count=1 ./...` (с БД) → весь набор PASS.
- [ ] **Step 5:** Commit `feat(lists): reference catalog works by type+id`.

### Task 7: Документация для фронта

**Files:**
- Create: `docs/frontend-catalog-types.md`
- Modify: `docs/frontend-localization.md` (строка про `mediaObject.title`/`originalTitle` в `en`; удалить раздел про `POST /admin/review-types`)

- [ ] **Step 1:** Описать таблицу «было → стало» из раздела API спеки, правила ошибок (404 для пути, 422 `mediaObjectType`/`mediaObjectId`), примеры запроса создания обзора и элемента шаблона, удаление `POST /admin/review-types`, локализацию названия.
- [ ] **Step 2:** Сверить каждый путь и поле документа с `routes.go`/JSON-структурами (`grep -rn "media-objects\|mediaObjectType" internal`).
- [ ] **Step 3:** Commit `docs: describe per-type catalog API for frontend`.
