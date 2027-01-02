# Capability Map: Review Mini App

Статус: утверждена 2026-09-19.

Индекс модулей. Спеки: `SPEC-<id>.md`. Форма кода: `.cursor/rules/architecture.mdc`. Стек: `.cursor/rules/stack.mdc`.

## Intent

Telegram Mini App для обзоров цифровых тайтлов. Сначала свой круг, каркас сразу под публичный рост. Друзьям — полный MVP (визивиг, медиа, голоса, геймификация, метка релиза), не текстовый срез.

## Модули

| Module id | Тип | Responsibility | Depends on |
|---|---|---|---|
| platform | infra, не BC | pgx pool, Redis, Goose, outbox, eventbus, Echo, slog, OTel, Prometheus, health | — |
| auth | BC | Вход из браузера через подтверждение в боте и JWT; проверка Telegram `initData` | platform |
| users | BC | Профиль, аватар, `popularity_score`, EnsureUser по Telegram identity | auth (contract), media |
| media | BC | Загрузка изображений (`media_images`): JPEG/PNG/WebP по magic bytes, ≤300 КБ, ≤4096 px, вырезание EXIF/XMP/текстовых чанков без перекодирования, квота загрузок на пользователя. Хранение — локальный диск (`MEDIA_STORAGE_DIR`), S3 — будущая реализация того же порта. Без SVG и GIF | auth, users |
| catalog | BC | Тайтлы (`media_objects`): название, type, год, poster, `release_status`, поиск; пакетный импорт только admin | auth, media, reviews (коды типов) |
| reviews | BC | Один обзор на произведение: рабочая версия (`draft_*`, `revision`) и публичная (`title`, `rating`, `body`); единый HTML-текст ≤20 000 символов, с Ultimate ≤50 000 (`review_blocks` — legacy, только для отката), голоса (`review_votes`), просмотры (`review_views`), жалобы (`review_reports` + `report_reasons`, автоснятие по порогу). Справочник `review_types`. Статусы — конфиг модуля | catalog, media, users, billing (активна ли подписка) |
| social | BC | Подписки (`follows`) | users |
| feed | BC | Read-side лента: курсор, фильтр типов, режимы `following` / `popular` | reviews, lists, battles, social, users |
| search | BC | Read-side поиск: trends-табы (media / authors / types) + общий текстовый поиск (`@username`, название обзора, media object) | reviews, catalog, social, users |
| gamification | BC | Очки (не больше 3 оплаченных обзоров в сутки) + Steam-lite магазин косметики (`shop_items`, inventory, equipped keys; `reward_only` — набор за все достижения) + achievements (справочник, прогресс %, unlock + reward points). Consumers `review.published` / `review.voted` / `user.followed` / `list_result.published` / `list_result.voted` / `battle.published` / `battle.voted` | reviews, users, social, lists, battles, billing (view активных) |
| lists | BC | Топы и подборки (SPEC-lists): шаблоны (`list_templates` + элементы и тиры), неизменяемые снапшоты версий (`list_template_versions`), результаты (`list_results`, `list_result_entries`), жалобы (`list_reports`) и модерация администратором. Форматы `tiers` / `ranked` / `collection` | reviews (типы, причины жалоб), catalog, media, users |
| battles | BC | «Битва мнений»: вопрос и 2–4 варианта с картинками (`battles`, `battle_options`), один голос на пользователя (`battle_votes`), жалобы (`battle_reports`) и модерация администратором. Голоса по вариантам видят только автор и проголосовавшие. Своё фото ≤100 КБ | reviews (причины жалоб), catalog, media, users |
| billing | BC | Подписка review-hub ultimate: 50 Telegram Stars каждые 30 дней или 99 ₽ за 30 дней через ЮKassa (только сайт). Хранятся только платежи (`ultimate_payments`), «активна» — view `ultimate_users`: невозвращённый платёж и сутки после конца периода. Возвраты администратором, ежедневная сверка с провайдерами в worker. Предметы `ultimate_only` скрывает view `author_cosmetics` | auth, users |
| library | BC | Библиотека пользователя (`user_completions`): статус (`planned` / `in_progress` / `completed` / `dropped`), прогресс, быстрая оценка, вкладка профиля; журнал изменений (`library_events`). Быстрая оценка не входит в средний рейтинг. Consumer `review.published` завершает произведение у автора | catalog (ключи типов), reviews (событие, оценки обзоров), users |
| notifications | BC | Пуши в Telegram. Скелет сразу, хендлеры после ядра | users, social, reviews, lists, battles |

`cmd/bot` — процесс, не BC. `cmd/api`, `cmd/worker`, `cmd/migrator` — процессы.

## Порядок сборки

```
platform → auth → users, media → catalog, billing → reviews → lists, battles, social, library → feed, search, gamification → notifications
```

Циклов нет. `auth` не импортирует `users`: кладёт `TelegramIdentity` в context через `auth/contract`. `users` читает контракт и делает EnsureUser в своём middleware, который вешает composition root.

## События (Outbox)

| Событие | Продюсер | Консьюмеры |
|---|---|---|
| `review.published` | reviews | feed, gamification, users (popularity), notifications, library |
| `review.unpublished` | reviews | — (позже notifications; feed/search читают `status`) |
| `review.voted` | reviews | feed, users, notifications, gamification |
| `review.viewed` | reviews | feed (батч, не каждый хит) |
| `user.followed` | social | feed, notifications, gamification |
| `battle.voted` | battles | notifications, gamification |
| `list_result.voted` | lists | notifications, gamification |
| `media_object.created` | catalog | — (аудит/поиск) |
| `unlock.granted` | gamification | notifications (users — позже) |

Синхронно между BC — только `contract` (чтение, ACL). Side effects после write — только outbox в той же TX, что aggregate.

## Продуктовые инварианты

- Лента: два режима `following` и `popular`, фильтр типов в обоих. Курсор, page size 10.
- `release_status` принадлежит `catalog` (произведение). Обзор предлагает обновление.
- Без веб-скрапинга. Позже AniList/TMDB в то же поле.
- Косметика профиля (фон / рамка / подложка списка) — через очки и магазин; ачивки — прогресс по метрикам + unlock с очками (`docs/api-achievements.md`).
- Один опубликованный обзор на пару `(user, media_object)`. Правка — PATCH.
- `type` тайтла задаётся при импорте и не меняется через публичный API.
- Типы MVP, стартовый набор `review_types`: `manga`, `manhwa`, `manhua`, `light_novel`, `comic`, `book`, `series`, `movie`, `dorama`, `anime_series`, `anime_movie`, `cartoon_series`, `cartoon_movie`, `game`. Код `light_novel` — ранобэ, как в клиенте. Админ может добавить тип. Статусы публикации и релиза не расширяются через API.

## Вне скоупа

Kafka/NATS, скрапинг, комментарии, свободные теги, несколько опубликованных обзоров на один тайтл, микросервисы.

## Спеки

| Файл | Статус |
|---|---|
| [SPEC-platform.md](SPEC-platform.md) | утверждена, срез 1 реализован |
| [SPEC-auth.md](SPEC-auth.md) | утверждена, срез 1 реализован |
| SPEC-users.md | нет |
| SPEC-media.md | нет |
| SPEC-catalog.md | нет |
| SPEC-reviews.md | нет |
| SPEC-social.md | нет |
| SPEC-feed.md | нет |
| SPEC-gamification.md | нет (срез: [docs/api-gamification.md](docs/api-gamification.md), [docs/api-achievements.md](docs/api-achievements.md)) |
| SPEC-notifications.md | нет |
