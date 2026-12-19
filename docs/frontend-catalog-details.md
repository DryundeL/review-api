# Каталог: расширенные данные о произведении

Карточка произведения теперь содержит жанры, страны, описание, людей, ссылки на магазины и базы данных, а также поля, которые есть только у своего типа: тома у манги, платформы у игр, серии у сериалов. Изменение обратно совместимо: старые поля приходят как раньше.

## Чек-лист для фронта

1. **Жанры.** Читайте массив `genres`. Поле `info.genre` осталось, в нём первый жанр. Его можно убрать из клиента, когда переедете на `genres`.
2. **Страны.** `countries` — массив кодов ISO 3166-1 alpha-2 в верхнем регистре (`"JP"`, `"KR"`). Названия стран клиент берёт из своего словаря.
3. **Детали в `info`.** Каждое поле необязательное. Если поля нет, ничего не показывайте: пустых значений и `null` сервер не присылает.
4. **Описание.** `info.description` — обычный текст с переносами строк `\n`. Выводите его как текст (`textContent`, `white-space: pre-line`), не как HTML.
5. **Ссылки.** Ссылки из `info.links` рендерьте с `target="_blank" rel="noopener noreferrer nofollow"`. Иконку и подпись выбирайте по `kind`.
6. **Год и дата.** Если есть `info.releaseDate`, `info.releaseYear` всегда равен году этой даты.
7. **Язык.** Описание, имена людей и компаний и название серии приходят на языке из `Accept-Language`, как и `title`. Для `en` сервер подставляет английскую версию, если она есть, иначе русскую. Отдельно английская версия в ответе не приходит.

Затронуты `GET /v1/media-objects`, `GET /v1/media-objects/:type/:id` и ответ импорта. Объект `mediaObject` в обзорах, ленте и поиске не изменился.

## Данные для существующих произведений

Миграция 00047 заполняет новые поля у произведений, которые уже есть в каталоге. Данные взяты из Shikimori, AniList, Wikidata, русской Википедии, SteamSpy и OpenLibrary. Миграция заполняет только пустые поля и ничего не перезаписывает.

Полнота данных зависит от источника, поэтому у части произведений нет описания или людей. Жанры сведены к короткому списку для фильтров: английские коды в нижнем регистре. Подписи на русском хранит клиент.

- Все типы, кроме игр: `action`, `adventure`, `comedy`, `drama`, `romance`, `fantasy`, `sci-fi`, `horror`, `thriller`, `mystery`, `crime`, `historical`, `war`, `western`, `family`, `music`, `sports`, `biography`, `non-fiction`, `slice of life`, `psychological`, `supernatural`, `superhero`, `martial arts`, `school`, `isekai`, `mecha`, `erotic`, `lgbtq`.
- Игры: `action`, `adventure`, `rpg`, `strategy`, `simulation`, `shooter`, `platformer`, `puzzle`, `racing`, `sports`, `fighting`, `horror`, `survival`, `roguelike`, `visual novel`, `casual`, `mmo`, `indie`.

Миграция 00048 добавляет английские версии: описания из английской Википедии, AniList и OpenLibrary, имена людей и компаний латиницей из Shikimori и Wikidata. Английских описаний меньше, чем русских, поэтому у части произведений на английском приходит русский текст.

Миграция 00049 добавляет в каталог около 200 новых популярных произведений каждого типа (комиксов 158) из тех же источников, сразу с жанрами, деталями и английскими версиями. У части комиксов нет обложки. У маньхуа из AniList название может быть латиницей, а описание есть только на английском.

Первым в `genres` идёт основной жанр. Импорт пока не ограничивает жанры этим списком, поэтому неизвестный код показывайте как есть.

## Пример ответа

```json
{
  "id": "11111111-1111-4111-8111-111111111111",
  "type": "game",
  "title": "Elden Ring",
  "genres": ["Action RPG", "Souls-like"],
  "countries": ["JP"],
  "info": {
    "releaseStatus": "completed",
    "releaseYear": 2022,
    "genre": "Action RPG",
    "releaseDate": "2022-02-25",
    "description": "Первая строка\nВторая строка",
    "ageRating": "PEGI 16",
    "developers": ["FromSoftware"],
    "publishers": ["Bandai Namco"],
    "platforms": ["pc", "ps5", "xbox_series"],
    "gameModes": ["single_player", "multiplayer"],
    "links": [
      { "kind": "steam", "url": "https://store.steampowered.com/app/1245620/" },
      { "kind": "official", "url": "https://en.bandainamcoent.eu/elden-ring" }
    ]
  }
}
```

`genres` и `countries` приходят всегда, при отсутствии данных это пустые массивы.

## Поля `info`

### Общие для всех типов

| Поле | Тип | Описание |
|---|---|---|
| `releaseStatus` | string | как раньше: `announced`, `ongoing`, `completed`, `hiatus` |
| `releaseYear` | number | как раньше |
| `releaseDate` | string `YYYY-MM-DD` | дата выхода или начала выпуска |
| `description` | string | до 5000 символов, текст с `\n` |
| `alternativeTitles` | string[] | другие названия |
| `ageRating` | string | как в источнике: `18+`, `PG-13`, `PEGI 16` |
| `links` | `{kind, url}[]` | внешние страницы, см. ниже |

### По группам типов

| Группа | Типы | Поля |
|---|---|---|
| Комиксы | `manga`, `manhwa`, `manhua`, `comic` | `endDate`, `authors`, `artists`, `translators`, `publishers`, `volumes`, `chapters`, `demographic`, `format` |
| Ранобэ | `light_novel` | `endDate`, `authors`, `illustrators`, `translators`, `publishers`, `volumes`, `chapters`, `demographic` |
| Книги | `book` | `authors`, `illustrators`, `translators`, `publishers`, `isbn13`, `pages`, `language`, `seriesName`, `seriesNumber` |
| Сериалы | `series`, `dorama`, `anime_series`, `cartoon_series` | `endDate`, `creators`, `directors`, `writers`, `cast`, `studios`, `networks`, `seasons`, `episodes`, `episodeDuration`, `source` |
| Фильмы | `movie`, `anime_movie`, `cartoon_movie` | `directors`, `writers`, `cast`, `studios`, `runtime`, `source` |
| Игры | `game` | `developers`, `publishers`, `platforms`, `gameModes`, `earlyAccess` |

Списки людей и компаний (`authors`, `cast`, `studios` и т.п.) — это массивы строк. `episodeDuration` и `runtime` указаны в минутах. `language` — код ISO 639-1 (`"ru"`). `isbn13` — 13 цифр без дефисов. `earlyAccess` приходит только со значением `true`.

Значения-коды:

- `demographic`: `shonen`, `shojo`, `seinen`, `josei`, `kodomo`;
- `format`: `pages` (страницы), `webtoon` (вертикальная лента);
- `source` (первоисточник экранизации): `original`, `manga`, `manhwa`, `manhua`, `light_novel`, `novel`, `book`, `comic`, `game`, `other`;
- `platforms`: `pc`, `mac`, `linux`, `ps5`, `ps4`, `ps3`, `ps_vita`, `xbox_series`, `xbox_one`, `xbox_360`, `switch`, `switch_2`, `ios`, `android`, `web`, `vr`;
- `gameModes`: `single_player`, `multiplayer`, `coop`.

Подписи для кодов хранит клиент. Если придёт неизвестный код, покажите его как есть: список кодов может расширяться.

## Ссылки (`info.links[].kind`)

У произведения не больше одной ссылки каждого вида. Все URL начинаются с `https://`. Сервер проверяет, что ссылка ведёт на домен, указанный для её вида, поэтому ссылка `steam` всегда ведёт в Steam.

| Типы | `kind` |
|---|---|
| все | `official` (любой публичный сайт), `wikipedia` |
| комиксы | `mal`, `anilist`, `shikimori`, `mangaupdates`, `webtoon`, `mangaplus`, `kakao`, `goodreads` |
| ранобэ | `mal`, `anilist`, `shikimori`, `novelupdates`, `kakao`, `goodreads`, `litres` |
| книги | `goodreads`, `openlibrary`, `litres` |
| сериалы и фильмы | `imdb`, `tmdb`, `kinopoisk`, `mydramalist`, `mal`, `anilist`, `shikimori`, `netflix`, `crunchyroll`, `trailer` |
| игры | `steam`, `gog`, `epic`, `playstation`, `xbox`, `nintendo`, `app_store`, `google_play`, `itch`, `howlongtobeat`, `trailer` |

`trailer` — ссылка на YouTube или Vimeo.

## Админка: импорт

`POST /v1/admin/media-objects/import` принимает новые поля.

- **JSON.** Рядом с `title` и `type` можно передать `genres` и `countries`. Детали передаются в `info`. Старая форма с плоскими полями `genre`, `releaseYear` и `releaseStatus` по-прежнему работает, но её нельзя совмещать с `info`. Жанр из `genre` или `info.genre` добавляется первым в `genres`.
- **CSV.** Добавлены колонки `genres` и `countries`, значения внутри ячейки разделяются символом `|`: `Action RPG|Souls-like`. Детали передаются JSON-строкой в колонке `info`, как раньше.
- **Английская версия.** В `info.en` можно передать английские версии полей `description`, `seriesName` и списков людей и компаний (`authors`, `directors`, `cast`, `studios`, `developers` и т.д.). Правила те же, что у основных полей. Ошибка в них приходит с префиксом: `en.description`, `en.cast`.
- **Ограничения.** До 10 жанров и до 10 стран. В каждом списке людей и названий до 20 элементов, в `cast` до 50. Каждое значение — до 200 символов. Повторы, в том числе отличающиеся только регистром, удаляются. Тело запроса — не больше 8 МБ.

Ошибки валидации приходят в прежнем формате: 422 `VALIDATION_ERROR`, в `details.field` указано имя поля (`platforms`, `links`, `isbn13` и т.д.), в `details.index` — номер строки. Поле, которое не относится к типу произведения (например, `platforms` у фильма), тоже даёт 422 с именем этого поля. Если `releaseDate` и `releaseYear` указывают на разные годы, ошибка приходит в поле `releaseYear`; если `endDate` раньше `releaseDate` — в поле `endDate`.
