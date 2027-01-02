# «Где посмотреть»: контракт для фронтенда

В `info.links` у фильмов и сериалов появились новые виды ссылок: легальные
онлайн-кинотеатры, российские и зарубежные. Формат прежний, `{ "kind", "url" }`. Плеера и `iframe` нет,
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
| `justwatch` | JustWatch | `justwatch.com` |
| `prime_video` | Prime Video | `primevideo.com` |
| `disney_plus` | Disney+ | `disneyplus.com` |
| `hbo_max` | HBO Max | `hbomax.com`, `max.com` |
| `apple_tv` | Apple TV | `tv.apple.com` |
| `paramount_plus` | Paramount+ | `paramountplus.com` |
| `peacock` | Peacock | `peacocktv.com` |
| `mubi` | MUBI | `mubi.com` |
| `tubi` | Tubi | `tubitv.com` |
| `viki` | Viki | `viki.com` |

JustWatch сам ничего не показывает: это каталог, который перечисляет, в каких
сервисах фильм доступен по подписке, в аренду или бесплатно.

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

Сервер их не присылает, адрес собирает клиент. Набор зависит от языка
интерфейса.

### Русский интерфейс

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

### Английский интерфейс

| Сервис | Адрес | Для каких типов |
|---|---|---|
| JustWatch | `https://www.justwatch.com/us/search?q={название}` | все |
| Crunchyroll | `https://www.crunchyroll.com/search?q={название}` | `anime_series`, `anime_movie` |
| Viki | `https://www.viki.com/search?q={название}` | `dorama` |

Проверено в браузере 2 января 2027 года, не из США. `us` в адресе JustWatch —
страна, для которой показана доступность. Без страны адрес отдаёт 404. Для
Великобритании работает `uk`, остальные страны не проверялись.

В `title` для `en` приходит `originalTitle`, и это не всегда английское
название: у дорам часто корейское или китайское, у аниме бывает ромадзи.
JustWatch и Viki по таким названиям находят. Crunchyroll находит не всегда: по
«Shingeki no Kyojin» он показал другое аниме.

Для остальных сервисов возможна только кнопка «Открыть»:

- Netflix до поиска требует войти.
- Prime Video, Disney+, Tubi, Paramount+ и Peacock не открылись из нашей
  страны, проверить их не удалось. У HBO Max проверенный адрес отдал 404.
- Apple TV нашёл только собственные сериалы, MUBI результатов не показал.

Их наличие и так видно на странице JustWatch.

### Пример

```js
const SEARCH = {
  ru: {
    kinopoisk: (q) => `https://www.kinopoisk.ru/index.php?kp_query=${q}`,
    ivi: (q) => `https://www.ivi.tv/search?ivi_search=${q}`,
    okko: (q) => `https://okko.tv/search/${q}`,
    start: (q) => `https://start.ru/search?q=${q}`,
    premier: (q) => `https://premier.one/search?query=${q}`,
    smotrim: (q) => `https://smotrim.ru/search?query=${q}`,
    mosfilm: (q) => `https://www.mosfilm.ru/search/?search=${q}`,
  },
  en: {
    justwatch: (q) => `https://www.justwatch.com/us/search?q=${q}`,
    crunchyroll: (q) => `https://www.crunchyroll.com/search?q=${q}`,
    viki: (q) => `https://www.viki.com/search?q=${q}`,
  },
};

function watchButton(kind, mediaObject, locale) {
  const link = mediaObject.info.links?.find((l) => l.kind === kind);
  if (link) return { action: "open", url: link.url };
  const search = SEARCH[locale]?.[kind];
  return search ? { action: "find", url: search(encodeURIComponent(mediaObject.title)) } : null;
}
```

Название обязательно пропускайте через `encodeURIComponent`: в нём бывают `/`,
`+`, `&`, `#` и `?`.

## Какие кнопки и когда

- **Типы:** только фильмы и сериалы из списка выше.
- **Русский интерфейс.** Сразу видны Кинопоиск, Иви, Okko. Под «Ещё»: START,
  PREMIER, Смотрим.
- **Английский интерфейс.** Первым JustWatch, затем Crunchyroll у аниме и Viki у
  дорам.
- **Прямые ссылки** из `info.links` показывайте в обоих интерфейсах.
- **Мосфильм:** только для `movie`, у которого в `countries` есть `SU`.
- **Не вышло:** при `releaseStatus = "announced"` блок не показывайте.
- **Не смешивайте поиски.** Русского названия в ответе для `en` нет, и
  российские кинотеатры по оригинальному ищут хуже. Для `ru` приходит русское
  название, а зарубежным сервисам оно не подходит.

## Правила

1. Открывайте с `target="_blank" rel="noopener noreferrer nofollow"`.
2. Не обещайте, что фильм доступен. Годятся «Найти на Иви» и «Открыть на Иви»,
   не годятся «Смотреть на Иви» и «Смотреть бесплатно». По-английски: «Find on
   JustWatch» и «Open on Netflix», не «Watch on…». Каталог зависит от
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

У одного произведения может быть не больше 20 ссылок. Для `prime_video` годится
только `primevideo.com`, ссылки на `amazon.com` сервер отклонит.
