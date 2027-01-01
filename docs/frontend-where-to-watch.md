# «Где посмотреть»: контракт для фронтенда

В `info.links` у фильмов и сериалов появились новые виды ссылок: легальные
онлайн-кинотеатры. Формат прежний, `{ "kind", "url" }`. Плеера и `iframe` нет,
ссылка открывает страницу кинотеатра.

## Виды ссылок

| `kind` | Подпись | Домен |
|---|---|---|
| `ivi` | Иви | `ivi.ru`, `ivi.tv` |
| `okko` | Okko | `okko.tv` |
| `kion` | KION | `kion.ru` |
| `wink` | Wink | `wink.ru` |
| `premier` | PREMIER | `premier.one` |
| `start` | START | `start.ru` |
| `smotrim` | Смотрим | `smotrim.ru` |
| `mosfilm` | Мосфильм | `mosfilm.ru` |
| `netflix` | Netflix | `netflix.com` (был раньше) |
| `crunchyroll` | Crunchyroll | `crunchyroll.com` (был раньше) |

Типы: `movie`, `anime_movie`, `cartoon_movie`, `series`, `dorama`,
`anime_series`, `cartoon_series`. У книг, комиксов и игр этих ссылок не бывает.

## Что показывать

Блок «Где посмотреть» состоит из кнопок двух видов. Для каждого кинотеатра
показывайте не больше одной кнопки:

1. В `info.links` есть ссылка этого `kind`: кнопка «Открыть на Иви», ведёт на
   `url` из ответа.
2. Ссылки нет: кнопка «Найти на Иви», ведёт на поиск кинотеатра по названию.

Прямых ссылок на кинотеатры сейчас почти ни у кого нет, поэтому в основном
будут кнопки «Найти на…». Исключение — Кинопоиск: ссылка `kinopoisk` есть у
большинства фильмов и сериалов, кроме аниме, и ведёт на точную страницу.

## Адреса поиска

Сервер их не присылает, адрес собирает клиент.

| Кинотеатр | Адрес |
|---|---|
| Кинопоиск | `https://www.kinopoisk.ru/index.php?kp_query={название}` |
| Иви | `https://www.ivi.tv/search?ivi_search={название}` |
| Okko | `https://okko.tv/search/{название}` |
| START | `https://start.ru/search?q={название}` |
| PREMIER | `https://premier.one/search?query={название}` |
| Смотрим | `https://smotrim.ru/search?query={название}` |
| Мосфильм | `https://www.mosfilm.ru/search/?search={название}` |

Проверено в браузере 1 января 2027 года, не с российского адреса. Имена
параметров у всех разные, и похожие не работают: например, `ivi.tv/search?q=`
открывает пустой поиск.

KION и Wink в списке нет. KION по такой ссылке ничего не показал, Wink закрыт
вне России, проверить его не удалось. Для них возможна только кнопка «Открыть».

```js
const SEARCH = {
  kinopoisk: (q) => `https://www.kinopoisk.ru/index.php?kp_query=${q}`,
  ivi: (q) => `https://www.ivi.tv/search?ivi_search=${q}`,
  okko: (q) => `https://okko.tv/search/${q}`,
  start: (q) => `https://start.ru/search?q=${q}`,
  premier: (q) => `https://premier.one/search?query=${q}`,
  smotrim: (q) => `https://smotrim.ru/search?query=${q}`,
  mosfilm: (q) => `https://www.mosfilm.ru/search/?search=${q}`,
};

function watchButton(kind, mediaObject) {
  const link = mediaObject.info.links?.find((l) => l.kind === kind);
  if (link) return { action: "open", url: link.url };
  const search = SEARCH[kind];
  return search ? { action: "find", url: search(encodeURIComponent(mediaObject.title)) } : null;
}
```

Название обязательно пропускайте через `encodeURIComponent`: в нём бывают `/`,
`+`, `&`, `#` и `?`.

## Какие кнопки и когда

- **Типы:** только фильмы и сериалы из списка выше.
- **Сразу видны:** Кинопоиск, Иви, Okko. **Под «Ещё»:** START, PREMIER, Смотрим.
- **Мосфильм:** только для `movie`, у которого в `countries` есть `SU`.
- **Не вышло:** при `releaseStatus = "announced"` блок не показывайте.
- **Только русский интерфейс.** Для `en` сервер отдаёт в `title` английское
  название, а русского в ответе нет, и российские кинотеатры ищут по нему хуже.
  В английском интерфейсе показывайте только прямые ссылки.

## Правила

1. Открывайте с `target="_blank" rel="noopener noreferrer nofollow"`.
2. Не обещайте, что фильм доступен. Годятся «Найти на Иви» и «Открыть на Иви»,
   не годятся «Смотреть на Иви» и «Смотреть бесплатно». Каталог зависит от
   страны и подписки, сервер наличие не проверяет.
3. Поиск может ничего не найти или показать похожее: Okko выдаёт случайные
   фильмы даже на бессмысленный запрос.
4. Не запрашивайте эти адреса из кода и не встраивайте в `iframe`, это обычные
   ссылки.
5. Незнакомый `kind` не должен ломать страницу: список может расширяться.

## Импорт

`POST /v1/admin/media-objects/import` принимает новые виды в `info.links`.
Ссылка на чужой домен или не для того типа даёт 422 `VALIDATION_ERROR` с
`details.field = "links"`. Импорт только создаёт произведения, добавить ссылку
к существующему он не может.
