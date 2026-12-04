# Каталог по типам: изменения API

Каждый тип произведения хранится в своей таблице, поэтому один UUID больше не определяет произведение. Произведение адресуется парой `(type, id)`. Изменение ломающее: старые пути и поля перестали работать.

## Коды типов

`manga`, `manhwa`, `manhua`, `light_novel`, `comic`, `book`, `series`, `movie`, `dorama`, `anime_series`, `anime_movie`, `cartoon_series`, `cartoon_movie`, `game`.

Одно и то же значение `id` может встречаться в разных типах, поэтому передавайте тип всегда вместе с `id`. Объект произведения в ответах содержит оба поля: `type` и `id`.

## Было и стало

| Было | Стало |
| --- | --- |
| `GET /media-objects/:id` | `GET /media-objects/:type/:id` |
| `GET /media-objects/:id/top-reviews` | `GET /media-objects/:type/:id/top-reviews` |
| `?mediaObjectId=` в `GET /reviews` и `GET /reviews/draft` | `?mediaObjectType=&mediaObjectId=`, оба параметра обязательны |
| Тело `POST /reviews`: `mediaObjectId` | `mediaObjectType` и `mediaObjectId` |
| Элементы шаблона списка: `mediaObjectId` | `mediaObjectType` и `mediaObjectId` |
| `GET /media-objects?type=` с неизвестным типом возвращал пустой список | 422, поле `type` |
| `POST /admin/review-types` | удалён |

Ответы шаблонов списков теперь отдают в элементе `mediaObjectType` рядом с `mediaObjectId` (оба поля есть, только если элемент привязан к произведению). Остальные ответы (обзоры, лента, поиск, каталог) уже отдают объект произведения с полями `id` и `type`.

## Ошибки

Формат ошибок прежний.

| Ситуация | Ответ |
| --- | --- |
| Неизвестный `:type` или некорректный `:id` в пути (`GET /media-objects/:type/:id`, `GET /media-objects/:type/:id/top-reviews`) | 404 `NOT_FOUND` |
| Хорошо сформированный `:type` и `:id`, но произведения нет | 404 `NOT_FOUND` |
| `GET /reviews`, `GET /reviews/draft`: неизвестный или пустой `mediaObjectType` | 422 `VALIDATION_ERROR`, `details.field = "mediaObjectType"` |
| То же: пустой или некорректный `mediaObjectId` | 422 `VALIDATION_ERROR`, `details.field = "mediaObjectId"` |
| `POST /reviews`: те же случаи | 422, поля `mediaObjectType` / `mediaObjectId` |
| `POST /reviews`: произведения с такой парой нет | 422, `details.field = "mediaObjectId"` |
| `GET /media-objects?type=` с неизвестным типом | 422 `VALIDATION_ERROR`, поле `type` |

Проверяется сначала тип, затем `id`: при двух ошибках сразу вернётся `mediaObjectType`.

## Пример: создание обзора

```http
POST /v1/reviews
Authorization: Bearer <token>
Content-Type: application/json

{
  "mediaObjectType": "movie",
  "mediaObjectId": "11111111-1111-4111-8111-111111111111",
  "title": "Заголовок",
  "rating": 8,
  "body": "Текст обзора"
}
```

Остальное поведение прежнее: 201 при создании, 200 при возврате существующего черновика.

Запрос обзоров произведения: `GET /v1/reviews?mediaObjectType=movie&mediaObjectId=11111111-1111-4111-8111-111111111111`.

Топ обзоров: `GET /v1/media-objects/movie/11111111-1111-4111-8111-111111111111/top-reviews`.

## Пример: элемент шаблона списка

```json
{
  "items": [
    {
      "title": "Матрица",
      "mediaObjectType": "movie",
      "mediaObjectId": "11111111-1111-4111-8111-111111111111"
    },
    {
      "title": "Элемент без привязки"
    }
  ]
}
```

Правила для `PUT` шаблона (поля `items.mediaObjectType` и `items.mediaObjectId`, индекс элемента передаётся в ошибке как раньше):

- Поля передаются парой или не передаются вовсе. Если указано одно из них, 422 с `reason = "required"` для отсутствующего поля.
- Неизвестный тип, некорректный UUID или произведение не найдено: 422 с `reason = "invalid"` (для неизвестного типа поле `items.mediaObjectType`, в остальных случаях `items.mediaObjectId`).
- Остальные причины для `items.mediaObjectId` не изменились: `duplicate` (одно произведение дважды), `immutable` (смена привязки у существующего элемента), `mismatch` (произведение не подходит типу шаблона).

## Удаление `POST /admin/review-types`

Создавать типы обзоров через админку больше нельзя: набор типов фиксирован кодами выше. `GET /admin/review-types` и `PATCH /admin/review-types/:code` остались; `PATCH` по-прежнему принимает `labelEn`.

## Локализация названия

В локали `en` поле `title` произведения (в каталоге, поиске, ленте и объекте `mediaObject` обзоров) равно `originalTitle`, если оно не пустое; иначе возвращается русское название. Снимки названий в элементах списков (`items[].title`) не переводятся.
