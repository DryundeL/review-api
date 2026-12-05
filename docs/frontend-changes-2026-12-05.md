# Изменения API от 2026-12-05

Два изменения: локализация ответов (не ломает API) и адресация произведений парой «тип + UUID» (ломает).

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
