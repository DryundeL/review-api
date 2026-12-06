# Изменения API от 2026-12-05

Пять изменений: адресация произведений парой «тип + UUID» (ломает API), локализация ответов, sitemap произведений, тема оформления в настройках и просмотры гостей (последние четыре не ломают API).

## 1. Произведение теперь адресуется парой `type` + `id`

Каждый тип произведения хранится отдельно, поэтому `id` уникален только внутри своего типа. Везде, где фронт передаёт произведение, нужен и тип.

| Было | Стало |
| --- | --- |
| `GET /media-objects/:id` | `GET /media-objects/:type/:id` |
| `GET /media-objects/:id/top-reviews` | `GET /media-objects/:type/:id/top-reviews` |
| `GET /reviews?mediaObjectId=` | `GET /reviews?mediaObjectType=&mediaObjectId=` (оба обязательны) |
| `GET /reviews/draft?mediaObjectId=` | `GET /reviews/draft?mediaObjectType=&mediaObjectId=` (оба обязательны) |
| `POST /reviews`: `{ "mediaObjectId": … }` | `{ "mediaObjectType": …, "mediaObjectId": … }` |
| `PUT` шаблона списка, элемент: `mediaObjectId` | `mediaObjectType` + `mediaObjectId` (оба или ни одного) |
| Ответ шаблона списка, элемент: `mediaObjectId` | `mediaObjectType` + `mediaObjectId` |
| `GET /media-objects?type=<неизвестный>` → пустой список | 422, поле `type` |
| `POST /admin/review-types` | удалён (`PATCH /admin/review-types/:code` остался) |

Остальные ответы не менялись. Тип для ссылок брать из уже приходящих полей: `type` у произведения в каталоге, поиске и трендах; `mediaObject.type` в обзорах и ленте; `mediaObjectType` в элементах шаблонов.

Новые ошибки валидации (422): поле `mediaObjectType` (неизвестный или пустой тип), в шаблонах — `items.mediaObjectType`. Если в элементе шаблона передано только одно поле из пары — `reason: "required"` для недостающего.

Коды типов: `manga`, `manhwa`, `manhua`, `light_novel`, `comic`, `book`, `series`, `movie`, `dorama`, `anime_series`, `anime_movie`, `cartoon_series`, `cartoon_movie`, `game`.

## 2. Ответы на языке пользователя

Системные тексты приходят на `ru` или `en`. Язык берётся из `language` в настройках пользователя (запрос с токеном), иначе из заголовка `Accept-Language`, по умолчанию `ru`. Для гостей передавайте `Accept-Language: en` / `ru` по языку интерфейса.

Переводятся:
- `label` в `GET /review-types`, `GET /review-statuses`, `GET /report-reasons`, `GET /search/trends?tab=types`;
- `title`, `text` в настройках уведомлений; `title`, `body` в `GET /notifications`;
- `title` произведения в `en`: берётся `originalTitle`, если он заполнен, иначе русское название.

Не переводятся: заголовки и тексты обзоров, списки и названия в их элементах, комментарии, имена пользователей.

В админке `PATCH /admin/review-types/:code` принимает необязательное `labelEn`.

Подробности: [frontend-catalog-types.md](frontend-catalog-types.md), [frontend-localization.md](frontend-localization.md).

## 3. Sitemap: произведения и `updatedAt`

- Новый `GET /sitemap/media?limit=&cursor=` возвращает только произведения, у которых есть опубликованный обзор. Элемент ответа — `{ "type", "id", "updatedAt" }`, курсор непрозрачный, `limit` до 1000.
- В элементы `GET /sitemap/reviews` и `GET /sitemap/authors` добавлено поле `updatedAt` (UTC, с точностью до секунды) для `<lastmod>`. Существующие поля не менялись.

Подробности: [frontend-api-changes.md](frontend-api-changes.md#данные-для-sitemap).

## 4. Тема оформления в настройках

- `GET /settings` и ответ `PATCH /settings` содержат поле `theme`: `"system"` | `"dark"` | `"light"`. У существующих пользователей — `"system"`.
- `PATCH /settings` принимает `{ "theme": "light" }`; остальные поля можно не передавать, они не меняются. Ответ — полные настройки.
- Любое другое значение (включая другой регистр, `""`) → 422 `VALIDATION_ERROR`, `details.field = "theme"`.

## 5. Просмотры гостей

`PUT /reviews/:id/view` и `PUT /list-results/:id/view` теперь работают без входа: просмотры гостей тоже попадают во `viewsCount`.

- Вошедший пользователь — как раньше: с `Authorization`, один просмотр на пользователя.
- Гость — без `Authorization`, с заголовком `X-Visitor-Id: <UUID>`. Один просмотр на `X-Visitor-Id`.
  - UUID генерировать один раз (`crypto.randomUUID()`) и хранить в `localStorage`; не создавать новый на каждый просмотр.
  - Нет заголовка или он не UUID в виде `xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx` — 400 `INVALID_VISITOR_ID`.
- Гостевые просмотры ограничены по IP (общий лимит на обзоры и топы); сверх него — 429 `RATE_LIMITED`, при сбое лимитера — 503. Просмотр — фоновый запрос: ошибки не показывать пользователю и не повторять.
- Гость, вошедший позже, может засчитаться ещё раз как пользователь.
