# Frontend: библиотека (статус, прогресс, быстрая оценка)

Заменяет [отметки «пройдено»](frontend-completions.md). Прежние методы работают, пока не выпущен
новый клиент. Старые отметки стали записями в статусе `completed` с прежними датами.

Все пути начинаются с `/v1`, все ответы приходят с `Cache-Control: no-store`.

## 1. Запись о произведении

```http
GET    /v1/media-objects/:type/:id/library-entry
PATCH  /v1/media-objects/:type/:id/library-entry
DELETE /v1/media-objects/:type/:id/library-entry
Authorization: Bearer <jwt>
```

`GET` и `PATCH` отвечают `200`:

```json
{
  "entry": {
    "status": "in_progress",
    "progress": 7,
    "progressTotal": 12,
    "progressUnit": "episodes",
    "rating": 8,
    "reviewRating": null,
    "reviewId": null,
    "startedAt": "2026-12-22T10:00:00Z",
    "completedAt": null,
    "updatedAt": "2026-12-22T18:30:00Z"
  }
}
```

Все ключи присутствуют всегда, отсутствующее значение — `null`. Если записи нет, `GET` возвращает
`{"entry": null}`. `DELETE` отвечает `204`, в том числе когда записи нет.

| Поле | Значения |
|---|---|
| `status` | `planned`, `in_progress`, `completed`, `dropped` |
| `progress` | 0…100000 или `null` |
| `progressTotal` | Число из каталога; `null`, если неизвестно |
| `progressUnit` | `episodes` — `series`, `dorama`, `anime_series`, `cartoon_series`; `chapters` — `manga`, `manhwa`, `manhua`, `comic`, `light_novel`; `pages` — `book`; `null` — фильмы и игры |
| `rating` | Быстрая оценка 1…10 или `null`; в средний рейтинг не входит |
| `reviewRating`, `reviewId` | Оценка и id опубликованного обзора пользователя или `null` |

### Изменение

`PATCH` создаёт запись, если её нет. Передавайте только изменённые поля `status`, `progress`,
`rating`. Пропущенное поле не меняется, `null` очищает `progress` или `rating`.

- Новой записи нужен `status` или `progress` больше нуля. Одной оценки мало: ошибка `status`.
- `progress` — итоговое значение, а не прибавка, поэтому запрос можно безопасно повторить.
- `progress` больше нуля без `status` переводит новую или запланированную запись в `in_progress`.
  Статусы `completed` и `dropped` не меняются.
- У фильмов и игр прогресса нет: любое значение, включая `null`, — ошибка `progress`.
- Последняя серия не завершает произведение: предложите это пользователю.
- `startedAt` и `completedAt` ставит сервер. Если вернуть прежний статус в течение 10 минут,
  вернутся и прежние даты.
- Публикация обзора переводит запись в `completed`.

### Отображение

- Показывайте `reviewRating`, если он есть, со ссылкой на обзор; иначе `rating`.
- Если `progress` больше `progressTotal`, скройте общее число: каталог мог устареть.
- У завершённых записей счётчик не нужен.
- `DELETE` безвозвратно удаляет и историю изменений. Если есть прогресс или оценка, попросите
  подтверждение.

## 2. Библиотека

```http
GET /v1/profile/library?status=&type=&limit=20&offset=0        (своя, нужен Bearer)
GET /v1/profiles/:id/library?status=&type=&limit=20&offset=0
```

```json
{
  "items": [
    {
      "mediaObject": {
        "id": "22222222-2222-4222-8222-222222222222",
        "type": "anime_series",
        "title": "Фрирен",
        "originalTitle": "Sousou no Frieren",
        "posterUrl": "https://example.com/poster.webp"
      },
      "entry": { "status": "in_progress", "progress": 7 }
    }
  ],
  "total": 1,
  "statusCounts": { "planned": 0, "inProgress": 1, "completed": 0, "dropped": 0 }
}
```

`entry` здесь сокращён: приходят все поля из раздела 1. `originalTitle` и `posterUrl` не приходят,
если пусты.

- `status` и `type` необязательны. `limit` — 1…50, по умолчанию 20, большее значение урезается.
  `offset` — 0…10 000.
- `total` учитывает оба фильтра. `statusCounts` учитывает только `type` и подходит для счётчиков
  на вкладках статусов.
- `status=completed` сортируется по `completedAt`, остальные выборки — по `updatedAt`; новые первыми.
- Закрытый профиль, который зрителю не виден, отвечает `404`. В открытом видны все статусы,
  включая `planned`.

## 3. Ошибки

| Статус | Когда |
|---|---|
| `400 VALIDATION_ERROR` | Тело не читается: не JSON-объект, неизвестное поле, больше 1 КиБ |
| `401` | Нет или невалиден Bearer там, где он обязателен |
| `404 NOT_FOUND` | Нет такого произведения; профиль не найден или закрыт; запись удалили параллельно с `PATCH` |
| `422 VALIDATION_ERROR` | Неверное значение; поле в `details.field`: `body` (пустой `PATCH`), `status`, `progress`, `rating`, `mediaObjectType`, `mediaObjectId`, `type`, `limit`, `offset`, `id` |
