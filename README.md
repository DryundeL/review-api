# review-api

Telegram Mini App backend. Modular monolith: форма модуля как `analytic/project`, стек — Go 1.27, Echo, pgx, sqlc (позже), Goose, Redis, slog.

Карта: [CAPABILITY-MAP.md](CAPABILITY-MAP.md).

Планируемая активность — персональные топы и подборки:
[черновик требований](SPEC-lists.md).

Комментарии с вложенными ответами, курсорной загрузкой и уведомлениями:
[контракт для фронтенда](docs/frontend-comments.md).

## Docker и сервер

Настройка пользователя `wapp`, переменных окружения, запуск и откат:
[deploy/README.md](deploy/README.md). Конфигурация сервисов — `compose.yaml`.
Push в `main` автоматически запускает проверки, сборку образа и деплой
через GitHub Actions. В pull request выполняются только проверки и сборка.

## Запуск

```
cp .env.example .env   # DB_*, REDIS_*, TELEGRAM_BOT_TOKEN, TELEGRAM_BOT_USERNAME, SUPPORT_USERNAME, JWT_SECRET
go run ./cmd/migrator -command=up
go run ./cmd/api
go run ./cmd/worker
go run ./cmd/bot
```

- `GET /healthz` — процесс жив
- `GET /readyz` — PostgreSQL + Redis
- `GET /metrics` — Prometheus
- `POST /v1/auth/telegram` — Mini App, `Authorization: tma <initData>`, сразу `token`
- `POST /v1/auth/login` — вход из браузера, в ответе `url` на бота
- `POST /v1/auth/login/poll` — `{ "loginId" }`, пока не придёт `token`
- `GET /v1/profile` — `Authorization: Bearer <jwt>`
- `GET /v1/auth/identity` — `Authorization: tma <initData>`
- `GET /v1/review-types` — активные типы обзоров
- `GET /v1/review-statuses` — фиксированные статусы публикации и релиза
- `GET /v1/admin/review-types` — все типы, заголовок `X-Admin-Token`
- `PATCH /v1/admin/review-types/:code` — подпись, порядок, `isActive`, тот же заголовок
- `GET /v1/media-objects?q=&type=&limit=` — тайтлы каталога (поиск по `title` и `originalTitle`)
- `GET /v1/media-objects/:type/:id` — общая информация о произведении, включая `info`
- `GET /v1/media-objects/:type/:id/top-reviews` — до 5 опубликованных обзоров по лайкам (убывание); при равенстве — `created_at DESC, id DESC`. Ответ `{ "items": [...] }` в формате списка обзоров; без обзоров — пустой массив, неизвестный тип или UUID — 404. Авторизация необязательна; с Bearer возвращается голос пользователя. Параметры пагинации не применяются.
- `GET /v1/catalog` — типы каталога с числом произведений и жанрами, у которых есть своя страница
- `GET /v1/catalog/:type?genre=<slug>&page=` — страница каталога, 48 произведений; `GET /v1/catalog/:type/genres` — жанры типа. Подробнее: [frontend-api-changes.md](docs/frontend-api-changes.md)
- `POST /v1/media-objects/lookup` — `{ "url": "..." }`, только с подпиской: прочитать произведение по ссылке. Ответ — `existing` или `candidate` и `similar`. Не больше 30 запросов к источникам в час
- `POST /v1/media-objects` — `{ "url": "..." }`, только с подпиской: добавить произведение в каталог, 201 или 200, если оно уже есть. Не больше 10 за 24 часа
- `GET /v1/admin/media-objects/added?cursor=&limit=` — что добавили люди, новые первыми (по умолчанию 20, не больше 100), заголовок `X-Admin-Token`
- `DELETE /v1/admin/media-objects/:type/:id` — удалить добавленное человеком, тот же заголовок. С обзорами — 409 `HAS_REVIEWS`; если произведение есть в библиотеках — 409 `IN_LIBRARIES` с числом, `?force=true` удалит и эти записи
- `POST /v1/admin/media-objects/import` — пакетный импорт JSON или CSV, заголовок `X-Admin-Token`
  - JSON: `{ "items": [{ "title": "Матрица", "originalTitle": "The Matrix", "type": "movie", "info": { "genre": "sci-fi", "releaseYear": 1999, "releaseStatus": "completed" } }] }`. Поля `posterUrl`, `externalSource`, `externalId` остаются на верхнем уровне.
  - CSV header: `title,original_title,type,info,poster_url,external_source,external_id`; обязательны `title,type,info`. В `info` — JSON-объект с экранированием по правилам CSV: `"{""genre"":""sci-fi"",""releaseYear"":1999,""releaseStatus"":""completed""}"`.
  - Старый формат импорта (JSON: `genre`, `releaseYear`, `releaseStatus`; CSV: `genre`, `release_year`, `release_status`) временно принимается. Нельзя смешивать `info` с непустыми прежними полями метаданных в одной записи.
  - В ответах каталога и импорта метаданные возвращаются только внутри `info`: `genre` (опциональная строка до 100 символов), `releaseYear` (опциональное целое 1800–2100), `releaseStatus` (обязательное: `announced`, `ongoing`, `completed`, `hiatus`). Это изменение контракта ответа для клиентов.
  - Миграция `00020` переносит существующие метаданные в `media_objects.info` (JSON NOT NULL) и удаляет прежние колонки; откат восстанавливает их. Применяйте миграцию вместе с новой версией API: старая версия с новой схемой несовместима.

## Доступ и приватность профиля

Просмотр опубликованных обзоров (`GET /v1/reviews/:id`), каталога, общей ленты и публичных профилей доступен без токена. Переданный Bearer проверяется; некорректный токен возвращает 401. Черновики видит только автор. Создание и изменение обзоров, голоса, жалобы, подписки, личный профиль, настройки, уведомления и покупки требуют авторизации. Административные маршруты сохраняют отдельную защиту.

Топы и подборки (шаблоны, тир-листы, жалобы, модерация) описаны в [контракте для фронтенда](docs/frontend-lists.md).

«Битва мнений» (опрос «что лучше» с картинками) описана в [контракте и плане для фронтенда](docs/frontend-battles.md).

Для генерации sitemap доступны публичные `GET /v1/sitemap/:entity` (`reviews`, `authors`) и `GET /v1/sitemap/media` (произведения с опубликованным обзором или описанием, ключ `type` + `id`). Пагинация курсорная, в элементах есть `updatedAt` для `<lastmod>`; у произведений без обзоров его нет. Черновики и закрытые профили исключены. Контракт и правила обхода описаны в [изменениях API для фронтенда](docs/frontend-api-changes.md#данные-для-sitemap).

`GET /v1/settings` возвращает `isProfilePrivate`; изменение: `PATCH /v1/settings` с `{"isProfilePrivate":true}`. По умолчанию профиль публичный. Страница приватного профиля и `/profiles/:id/reviews`, `/following`, `/followers`, `/achievements` доступны владельцу и одобренным подписчикам; остальным возвращается 404. Опубликованные обзоры остаются в общих лентах и доступны напрямую. Личные email и Telegram ID возвращаются только владельцу. Существующие подписчики сохраняются при включении приватности.

## review-hub ultimate

Платная подписка: своя аватарка, до 10 фото в обзоре, особые фоны, рамки, подложки, плашка за ником, значок и обзоры до 50 000 символов вместо 20 000. Два способа оплаты:

- Telegram Stars — 50 Stars каждые 30 дней, продлевает и отменяет сам Telegram;
- карта или СБП через ЮKassa — 99 ₽ за 30 дней, без автопродления. Только на сайте: в Mini App и боте эта оплата не упоминается. Без `YOOKASSA_SHOP_ID` и `YOOKASSA_SECRET_KEY` её нет, маршруты checkout и webhook отвечают 404.

Доступ активен, пока есть невозвращённый платёж, и ещё сутки после конца периода: продление от Telegram может задержаться. Купить за Stars можно, когда оплаченных дней не осталось; картой — когда их не больше 3 и нет действующей оплаты Stars. На оба способа вместе — 10 ссылок в час на пользователя, без Redis ответ 503.

- `GET /v1/billing/ultimate` — Bearer необязателен: гость получает только цены и `supportUrl`; `active`, `paidUntil`, `priceStars`, `cardPrice` (`{ "amount": 9900, "currency": "RUB" }`, сумма в копейках; `null` без ЮKassa), `provider`, `supportUrl`
- `POST /v1/billing/ultimate/invoice` — Bearer, в ответе `url` счёта в Telegram; 409 `ALREADY_ACTIVE`, если покупать рано
- `POST /v1/billing/ultimate/checkout` — Bearer, в ответе `url` страницы ЮKassa; те же ошибки
- `POST /v1/billing/webhooks/yookassa` — уведомления ЮKassa. Они не подписаны, поэтому из тела берётся только id, а сам платёж читается из API ЮKassa. Снаружи адрес — `https://<домен сайта>/api/v1/billing/webhooks/yookassa`
- `POST /v1/admin/billing/refunds` — полный возврат, заголовок `X-Admin-Token`: `{ "provider": "stars|yookassa", "paymentId": "..." }`. Ответ — `refunded` (`false`, пока ЮKassa обрабатывает возврат) и `renewalStopped` (остановлено ли продление Stars). Запрос можно повторять

Своя аватарка и фото загружаются через `POST /v1/media/images`, дальше используется `id` из ответа:

- `PUT /v1/profile/avatar` — Bearer, `{ "imageId": "..." }`; `DELETE /v1/profile/avatar` — убрать. Оба отвечают профилем, как `GET /v1/profile`; в своём профиле есть `hasCustomAvatar`. Аватарка квадратная, до 512 px и 100 КБ. Без подписки — 403 `ULTIMATE_REQUIRED`, неподходящий файл — 422 с `details.field: "imageId"` и `details.reason`: `not_found` или `invalid`. После окончания подписки в `photoUrl` снова фото из Telegram, выбранная аватарка вернётся с новой оплатой
- Фото в `body` обзора — `<img src="<url из ответа загрузки>">` между абзацами, не внутри других тегов; размеры подставляет сервер. Скрыть как спойлер: `||<img ...>||`. Причины отказа в `details.reason`: `too_many_photos`, `photo_not_found`, `ultimate_required`. Без подписки можно сохранять обзор с прежними фото, но не добавлять новые. `PUT /v1/reviews/:id/draft` с `"photosShown": true` означает, что редактор умеет показывать фото; без этого поля текст, из которого пропали все фото, не сохраняется — 422 `CLIENT_OUTDATED`
- `GET /v1/admin/review-reports?limit=` — обзоры с жалобами, последняя жалоба первой (по умолчанию 20, не больше 100), заголовок `X-Admin-Token`
- `DELETE /v1/admin/media/images/:id` — удалить чужое фото или аватарку, тот же заголовок. Файл стирается сразу, снова использовать его нельзя. Запрос можно повторять

Файл, который больше нигде не используется, worker удаляет через сутки.

Оплату Stars принимает бот; там же команды `/paysupport` и `/terms`. Worker при старте и раз в сутки сверяет платежи с Telegram и ЮKassa и записывает пропущенные. Настройка, выкладка и разбор возвратов: [deploy/README.md](deploy/README.md#review-hub-ultimate).

## Запросы на подписку

Все пути ниже начинаются с `/v1`. Изменения и входящие запросы требуют Bearer.

- `PUT /follows/:userId` — публичный профиль: 200, `{"followStatus":"following","isFollowing":true}`; приватный: создаёт запрос, 202, `{"followStatus":"pending","isFollowing":false}`. Это изменение прежнего ответа 204. Повторная подписка или дублирующий запрос возвращает 409.
- `POST /profiles/:id/follow-requests` — тот же механизм подписки: приватному профилю отправляет запрос, публичному создаёт подписку сразу.
- `GET /profiles/:id/follow-status` — `{"followStatus":"none|pending|following","isFollowing":false}`. Значение `isFollowing` равно true только для `following`. Просмотр без Bearer возвращает `none`; маршрут доступен даже при закрытом профиле и раскрывает только отношение текущего пользователя к нему. Неизвестный профиль — 404.
- `GET /profile/follow-requests?limit=20&offset=0` — входящие запросы текущему пользователю: `{"items":[{"userId":"UUID отправителя","username":"...","createdAt":"..."}]}` (также возвращаются `photoUrl`, если задан, и `isFollowing`). Максимальная выборка — 50, максимальный offset — 10000.
- `PUT /profile/follow-requests/:userId` — владелец принимает запрос отправителя, 204. Подписка и событие `user.followed` создаются атомарно; повторное принятие — 404.
- `DELETE /profile/follow-requests/:userId` — владелец отклоняет запрос, 204; подписка не создаётся.
- `DELETE /follows/:userId` — отправитель отменяет ожидающий запрос или удаляет свою подписку, 204; если отношения нет — 404.

`followStatus` также присутствует в ответах профиля вместе с совместимым `isFollowing`. Ожидающие запросы не входят в счётчики подписчиков, персональную ленту и начисление баллов за подписку. При открытии профиля ожидающие запросы автоматически не принимаются: отправитель может повторить подписку, либо владелец принять запрос. После отклонения или отмены статус — `none`.

Новый запрос создаёт событие `user.follow_requested` в той же транзакции. Worker создаёт владельцу уведомление типа `follow_request` («Заявка на подписку») с `actorId` отправителя. После одобрения отправитель получает `follow_approved`. Оно доступно через `GET /v1/notifications`; действие принятия выполняется существующим `PUT /v1/profile/follow-requests/:userId`. Дублирующий запрос не порождает новое событие, повторная обработка одного события не дублирует уведомление или сообщение Telegram.

Тип `follow_request` включён по умолчанию и доступен в `GET /v1/notification-settings`. Отключение: `PATCH /v1/notification-settings` с `{"items":[{"name":"follow_request","enabled":false}]}` — отключает этот тип полностью. Общий `allowNotifications=false` в `/v1/settings` отключает только отправку в Telegram, сохраняя уведомление в приложении. Для доставки работает существующий worker; прямых отправок из HTTP-запроса нет.

Перед запуском примените также `00023_follow_request_notifications.sql` (новый тип и его настройка). Откат удаляет уведомления этого типа и его настройку.

Перед запуском примените миграции `00021` (настройка приватности) и `00022` (запросы). Откат `00022` удаляет ожидающие запросы, сохраняя принятые подписки. Новая версия API требует обе миграции.

```
go test ./...
go build ./cmd/api ./cmd/worker ./cmd/bot ./cmd/migrator
```

Интеграционные проверки используют отдельные временные схемы PostgreSQL:

```sh
TEST_DATABASE_URL='postgres://USER:PASSWORD@localhost:5432/TEST_DB?sslmode=disable' go test -race ./...
```

Каталоги магазина и достижений возвращают поле `url`: `/storage/gamification/{code}.webp` и `/storage/achievements/{code}.webp` соответственно. Оно вычисляется БД из `code` (миграция `00025`, исправления `00026`/`00027`), в том числе для новых записей; передавать `url` при создании или изменении не нужно. Поле `code` остаётся идентификатором для покупки и экипировки. Пути соответствуют существующим файлам `.webp`; перенос файлов и изменение прав не требуются.

Поля `background`, `avatarFrame` и `backdrop` в `/v1/profile`, `/v1/profiles/:id`, а также в `equipped` ответа `/v1/gamification/me` и ответа `PUT /v1/gamification/equipped` содержат относительные URL `/storage/gamification/{code}.webp`. Невыбранные элементы не включаются в JSON. В запросе `PUT /v1/gamification/equipped` по-прежнему передаются коды.

В ленте, списках и карточках обзоров `author.avatarFrame` и `author.backdrop` также возвращаются как относительные URL картинок.

Миграция `00026` исправляет путь `shop_items.url` на `/storage/gamification/{code}.webp`. Миграция `00027` исправляет `achievements.url` на `/storage/achievements/{code}.webp`. Обе нужно применить перед запуском обновлённого API.

Миграция `00051` скрывает достижения за блоки обзора (`wordsmith_*`) и добавляет 18 достижений за топы. Прошлые публичные топы и лайки засчитываются сразу, вместе с очками. Новым кодам нужны картинки `/storage/achievements/{code}.webp`: `top_1`, `top_3`, `top_5`, `top_10`, `top_20`, `top_50`, `top_100`, `top_format_tiers`, `top_format_ranked`, `top_format_collection`, `top_liked_10`, `top_liked_25`, `top_liked_50`, `top_liked_100`, `top_liked_250`, `top_fan_10`, `top_fan_50`, `top_fan_100`.

Миграция `00053` поднимает цены всех предметов магазина в 3 раза, добавляет 11 достижений за битвы (прошлые битвы и голоса засчитываются сразу, вместе с очками) и набор за все достижения. Предметы набора помечены `reward_only`: цена 0, купить нельзя, выдаются автоматически тому, у кого открыты все действующие достижения. Перед запуском положите картинки в каталог хранилища: `achievements/{code}.webp` для `battle_1`, `battle_5`, `battle_10`, `battle_25`, `battle_voter_10`, `battle_voter_50`, `battle_voter_100`, `battle_crowd_10`, `battle_crowd_50`, `battle_crowd_100`, `battle_crowd_250` и `gamification/{code}.webp` для `complete_frame`, `complete_background`, `complete_backdrop`.

Миграция `00055` добавляет таблицу платежей `ultimate_payments` и 26 предметов Ultimate, в том числе двух новых видов: `nameplate` и `badge`. Они помечены `ultimate_only`: цена 0, купить за очки нельзя, надеть можно только с активной подпиской. После её окончания предметы скрываются, но выбор сохраняется. Перед запуском положите картинки в каталог хранилища: `gamification/{code}.webp` для `ultimate_{emerald,sapphire,amethyst}_{frame,background,backdrop,nameplate}` и `badge_{type}` на каждый из 14 стартовых типов обзоров. Откат удаляет все записи о платежах: сначала выгрузите `ultimate_payments`.

Очки за активность задают `POINTS_REVIEW_PUBLISH` (5), `POINTS_REVIEW_DAILY_LIMIT` (3 обзора за 24 часа, 0 — без лимита), `POINTS_LIKE_GIVEN` (0), `POINTS_LIKE_RECEIVED` (1) и `POINTS_FOLLOWER` (2). Значения из `.env` важнее значений по умолчанию, поэтому на сервере их нужно обновить вместе с выкладкой. Ноль отключает очки, но не прогресс достижений.
