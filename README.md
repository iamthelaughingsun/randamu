# randamu

Реверс-прокси для LLM API с пулом ключей и провайдерами. Пользователи получают ключ вида
`rnd_...` от нашего API и работают только с ним, а randamu распределяет запросы по пулу
ключей выбранного провайдера, следит за их здоровьем и ведёт аудит.

Провайдеры бывают двух видов:

- `gemini` — нативный протокол Gemini (`x-goog-api-key`);
- `openai` — любой OpenAI-совместимый API (`Authorization: Bearer`): Groq, OpenRouter,
  Cloudflare Workers AI, локальный vLLM и т.п.

```
 клиент (Gemini SDK / OpenAI SDK / curl)
        │  x-goog-api-key / Authorization: Bearer rnd_...
        ▼
 ┌─────────────────┐   1. аутентификация по SHA-256(key_hash)
 │     randamu     │   2. маршрут: /openai/<provider>/... или Gemini
 │   (Go, HTTP)    │   3. выбор ключа провайдера (LRU + SKIP LOCKED)
 └────────┬────────┘   4. подмена ключа, retry при 429/401/403/5xx
          │             5. стриминг ответа клиенту без буферизации
          │             6. асинхронный аудит в request_log
          │  ключ из пула провайдера
          ▼
 generativelanguage.googleapis.com / api.groq.com / ...   PostgreSQL (users, client_keys,
                                                          providers, upstream_keys,
                                                          file_routes, request_log)
```

## Домены и миниаппы

Один бинарник обслуживает несколько хостов (маршрутизация по `Host`):

| Хост | Что отдаёт |
|---|---|
| `randamu.crssr.ru` | веб-клиент randamu (+ `/app/v1` и `/agent/v1` same-origin) |
| `api.randamu.crssr.ru` | стандартное API (прокси Gemini/OpenAI) |
| `api.admin.randamu.crssr.ru` | админское API (`/admin/v1/*`) |
| `admin.randamu.crssr.ru` | Telegram-миниапп админки (+ `/admin/v1` same-origin) |
| `app.randamu.crssr.ru` | Telegram-миниапп пользователя (+ `/app/v1` same-origin) |

Неизвестный `Host` (localhost, тесты) обслуживает всё на одном адресе: сайт на `/`,
админка на `/admin/`, API на остальных путях.

### Telegram Mini Apps

Оба миниаппа логинятся через Telegram `initData` (подпись проверяется по токену бота,
см. `internal/tgauth`). Сессии — HMAC-подписанные токены, ключ выводится из
`RANDAMU_ADMIN_TOKEN` (его ротация разлогинивает все Telegram-сессии).

- **Админка** (`admin.randamu.crssr.ru`): `POST /admin/v1/auth/telegram` принимает
  `init_data` владельцев из `RANDAMU_TELEGRAM_ADMINS` и сотрудников из раздела «Команда».
  Сессия действует 12 часов. Смена или отзыв роли завершает старую сессию.
  `RANDAMU_ADMIN_TOKEN` даёт полный доступ владельца. Не передавайте его сотрудникам.
- **Пользователь** (`app.randamu.crssr.ru`): `POST /app/v1/auth/telegram` принимает
  `init_data` любого Telegram-пользователя, создаёт/находит `users` по `telegram_id`
  и выдаёт сессию с ролью `user` на 30 дней. Эндпоинты `/app/v1/me`,
  `/app/v1/client-keys` (список с расходом, создание, отзыв) — только свои ключи.

Настройка бота:

1. `@BotFather` → `/newbot` → токен пользовательского бота (`RANDAMU_TELEGRAM_BOT_TOKEN`).
   Для админки можно завести отдельного бота (`RANDAMU_TELEGRAM_ADMIN_BOT_TOKEN`);
   если он не задан, используется тот же бот.
2. У каждого бота: `/setmenubutton` (или `/newapp`) → URL миниаппа:
   `https://app.randamu.crssr.ru/` у пользовательского бота и
   `https://admin.randamu.crssr.ru/` у админского.
3. Задать окружение: `RANDAMU_TELEGRAM_BOT_TOKEN=<токен>`,
   `RANDAMU_TELEGRAM_ADMIN_BOT_TOKEN=<токен>`,
   `RANDAMU_TELEGRAM_ADMINS=<telegram user id через запятую>` (свой id — у `@userinfobot`).
4. Перезапустить randamu. Без токена эндпоинты `/auth/telegram` отвечают 503, а миниаппы
   показывают экран «откройте через Telegram».

## Вклад ключей и ранги

Пользователи сдают свои апстрим-ключи в общий пул и получают взамен инференс:

- **user** (обычный участник) — получает **70%** ёмкости своих активных сданных ключей
  (суточный лимит токенов), остальные 30% уходят в общий пул. Без сданных ключей инференс
  недоступен (прокси отвечает 429 `no contributed keys`).
- **premium** (закрытая тусовка) — безлимитный инференс.
- **admin** — безлимитный инференс; Telegram id из `RANDAMU_TELEGRAM_ADMINS` получают ранг
  `admin` автоматически при старте и при входе в админку.

Ёмкость ключа: `providers.default_daily_tokens` (токенов/сутки на ключ, задаётся в админке)
или переопределение `upstream_keys.daily_tokens`. Если ключ упёрся в квоту апстрима (429),
randamu запоминает, сколько токенов он отдал за сутки (`upstream_key_daily.capacity`), и
дальше считает ёмкостью это наблюдённое значение. `0` = ёмкость неизвестна (доля не ограничена).

Юзерский API (`/app/v1`, same-origin на `app.randamu.crssr.ru`):

- `GET /app/v1/providers` — включённые провайдеры для формы сдачи ключа;
- `GET /app/v1/upstream-keys` — свои сданные ключи. В «Мои ключи в пуле» владелец видит
  почту у провайдера (`email`) и описание (`label`), если они указаны;
- `POST /app/v1/upstream-keys` (`provider_id`, `api_key`, `email`, необязательный `label`),
  `DELETE /app/v1/upstream-keys/{id}` — добавление и удаление своих ключей; при добавлении ключ проверяется
  живым запросом к провайдеру, шифруется AES-GCM и привязывается к пользователю;
- `GET /app/v1/entitlement` — ранг, число сданных ключей, ёмкость, доля 70%, расход и остаток
  на сегодня.

## Консоль управления

В `/admin/` откройте «Команда» и назначьте сотруднику роль по Telegram ID.
Каждая следующая роль включает права предыдущей:

- Поддержка — сводка, аналитика, карточки и внутренние заметки.
- Модератор — журнал запросов, блокировка, отзыв сессий и клиентских ключей.
- Администратор — пул, лимиты, Premium, цены моделей, гайды, объявления, награды и просмотр аудита.
- Владелец — команда, провайдеры, выдача клиентских ключей, импорт и экспорт, настройки агента и оповещений.

Роль сотрудника не зависит от ранга пользователя. Premium не продаётся.
Назначайте его в карточке пользователя бессрочно или до даты. API: `PUT /admin/v1/accounts/{id}/policy`
с `{"rank":"premium"}` либо `{"rank":"user","premium_until":"2030-01-01T00:00:00Z"}`.
Передавайте и текущие лимиты: пропущенные значения обнуляются.

Стоимость — оценка по заданным ставкам за миллион токенов. Прогноз расхода не гарантирует остаток.
Токенные лимиты учитывают завершённые запросы с данными о расходе от провайдера.
Для Telegram-оповещений владельцам нужно начать диалог с ботом админки и включить уведомления.
Время ежедневной сводки — UTC.

В форме сдачи ключа доступны инструкции Google AI Studio и Groq Console для официальных
адресов `generativelanguage.googleapis.com` и `api.groq.com`. В «Гайды и новости» можно
редактировать шаги и добавлять снимки экрана. Не публикуйте секреты или личные данные.

## Персонаж

Нажмите на котика у костра или откройте «Персонаж». Выберите имя, класс,
окрас, цвета шерсти, узора, глаз и одежды. Гость сохраняет героя в браузере.
После входа нажмите «Создать героя»,
чтобы сохранить его в профиле. Класс и внешность можно менять без потери уровня.

За каждый уникальный ключ провайдера, принятый в пул, герой получает один
уровень. При первом запуске обновления учитываются активные ключи. Удаление
ключа не отнимает уровень, повторная сдача не даёт ещё один. Экипировка меняется
автоматически: Путник (1), Медь (2), Серебро (4), Золото (7), Астрал (11).
Характеристики героя не меняют лимиты ИИ.

`GET /app/v1/me` возвращает `character` и `hero_level`. `PUT /app/v1/character`
сохраняет только имя, класс и внешность текущего пользователя.

## ИИ-агент

В браузере и Telegram открывается один и тот же чат. Гость может составить запрос,
выбрать тему и посмотреть условия доступа. Для отправки нужно войти через Telegram
и добавить активный ключ в **Пул ключей** (premium/admin — без ключа).
В **Мой API** можно выпустить клиентский ключ `rnd_…` и скопировать пример запроса.

**Новый чат** (`Alt+N`) начинает отдельный диалог. История сохраняется на сервере,
`Ctrl+K` ищет по названиям, `/` переводит фокус в редактор. `Shift+Enter` переносит строку.
Скрепка вставляет в запрос текст из UTF-8-файла, общий лимит — 8 000 символов.
**Мои файлы** содержит результаты работы агента во всех диалогах пользователя.
Удаление чата очищает его контекст и историю, но не удаляет файлы.

- `agent/` — Go-сервис (distroless, без shell, uid 10002): на каждого пользователя свой
  workspace `/data/agent/users/<user_id>/workspace` и файл истории `history.json`;
  tool-loop с инструментами `sandbox_exec`, `read_file`, `write_file`, `list_files`.
  LLM — через пул randamu (`/v1beta/openai`, внутренний ключ `RANDAMU_AGENT_KEY` с рангом
  admin); админка управляет моделью, провайдером и лимитами через `/internal/settings`.
- `sandbox/` — один общий Docker-контейнер для выполнения кода: сеть отключена (internal
  network), non-root, read-only rootfs, лимиты CPU/RAM/времени; каждый запрос — свежий
  `/tmp/job-*`, после выполнения каталог удаляется. В образе: python3 (python-docx, openpyxl,
  python-pptx, reportlab, markdown), node, go, rust, gcc/g++, java, pandoc, zip.
- Инструмент агента `sandbox_exec`: запускает команду в песочнице, возвращает stdout/stderr
  и созданные файлы; файлы сохраняются в workspace пользователя. Так агент делает
  md/docx/xlsx/pptx/pdf, собирает программы и упаковывает их в zip.
- Go-шлюз: `app.randamu.crssr.ru/agent/v1/*` проверяет юзерскую сессию и право на агента,
  проксирует в `agent` с `X-User-ID`; скачивание файлов — `GET /agent/v1/files/{path}`
  только для владельца.

Переменные: `RANDAMU_AGENT_URL` (внутренний адрес agent, по умолчанию `http://agent:8000`),
`RANDAMU_AGENT_KEY` (клиентский ключ `rnd_…`, которым агент ходит в пул; создаётся
автоматически при старте), `RANDAMU_LLM_MODEL` (по умолчанию `gemini-3.5-flash-lite`).
Оба образа — `randamu` и `agent` — собираются на `gcr.io/distroless/static-debian12`
(healthcheck через подкоманду `healthcheck` самого бинарника).

## Возможности

- Провайдеры как сущность: каждый ключ пула принадлежит провайдеру (`gemini`, `openai`),
  пул, cooldown-ы и аудит считаются отдельно по провайдеру, Admin API умеет заводить,
  править и удалять провайдеров и их ключи.
- OpenAI-совместимый шлюз: `/openai/<provider>/...` проксируется в любой такой API (Groq,
  OpenRouter, Cloudflare, vLLM) с `Authorization: Bearer` из пула этого провайдера.
- Прозрачный прокси для всех HTTP-эндпоинтов Gemini API: `generateContent`,
  `streamGenerateContent` (SSE со стримингом в реальном времени), `embedContent`,
  `countTokens`, списки моделей, OpenAI-совместимый `/v1beta/openai/*` и Files API
  (`/upload/v1beta/files`, resumable upload через `X-Goog-Upload-*`, скачивание, удаление).
- Прокси для Gemini Live API (WebSocket): handshake выполняется с выбранным ключом из пула,
  отклонения (429/401/403/5xx) ретраятся с другим ключом до Upgrade, после 101 байты фреймов
  пересылаются как есть, без парсинга и перекодирования. Клиентский ключ из query-параметра
  подменяется на ключ из пула.
- Пул ключей с честным распределением: атомарный выбор наименее недавно использованного ключа
  (`FOR UPDATE SKIP LOCKED`), автоматические cooldown-ы по `Retry-After`/`retryDelay`,
  инвалидация ключей с 401.
- Ретраи с другим ключом при 429/401/403/408/5xx. Тело запроса спулится в память (до 8 MiB) или
  во временный файл, поэтому может быть воспроизведено для повторной попытки.
- Sticky-маршрутизация ресурсов, привязанных к проекту ключа: `files`, `cachedContents`,
  `batches`, `tunedModels`. Ресурс, созданный ключом A, дальше читается, меняется и удаляется тем
  же ключом A (иначе Gemini вернул бы 404 — ресурсы принадлежат проекту ключа).
- Входящий ключ никогда не уходит в Google: подменяется `x-goog-api-key`, `Authorization`
  и query-параметр `key`; при редиректах на другой хост секретные заголовки удаляются.
- Шифрование ключей Gemini на диске: AES-256-GCM, в базе только шифротекст и SHA-256
  fingerprint для дедупликации. Ключи randamu хранятся только в виде SHA-256 хеша.
- Асинхронный аудит запросов (токены, статус, задержка, попытки, модель, ключ) с batch-записью
  через `COPY`, не тормозящий прокси. Токены учитываются и в SSE-стриме (последний
  `usage`/`usageMetadata` чанк), и в WebSocket (Gemini Live `usageMetadata`, OpenAI realtime
  `response.usage`).
- Квоты на клиентский ключ: RPM, запросов в сутки (RPD), токенов в сутки и в месяц (UTC).
  0 = без лимита; RPM = 0 использует общий `RANDAMU_RATE_LIMIT_RPM`. Превышение — 429.
- Admin REST API + встроенные фронтенды (React и Nuxt UI): сайт, миниапп админки и
  миниапп пользователя, health/readiness эндпоинты, graceful shutdown, структурные
  JSON-логи, встроенные миграции с advisory lock.

## Быстрый старт

```bash
# 1. База
docker compose up -d postgres

# 2. Приложение (миграции применятся сами)
export RANDAMU_DATABASE_URL='postgres://randamu:randamu@localhost:5432/randamu?sslmode=disable'
export RANDAMU_ADMIN_TOKEN="$(openssl rand -base64 32)"
export RANDAMU_ENCRYPTION_KEY="$(openssl rand -base64 32)"
go run ./cmd/randamu
```

Или всё вместе в Docker: `docker compose up --build`.

## Конфигурация

Все настройки задаются переменными окружения (см. `.env.example`):

| Переменная | По умолчанию | Назначение |
|---|---|---|
| `RANDAMU_ADDR` | `:8080` | Адрес HTTP-сервера |
| `RANDAMU_DATABASE_URL` | — | DSN PostgreSQL (обязательно) |
| `RANDAMU_ADMIN_TOKEN` | — | Bearer-токен Admin API (обязательно) |
| `RANDAMU_ENCRYPTION_KEY` | — | 32 байта hex/base64 для AES-256-GCM (обязательно) |
| `RANDAMU_LOG_LEVEL` | `info` | `debug`/`info`/`warn`/`error` |
| `RANDAMU_TELEGRAM_BOT_TOKEN` | — | Токен пользовательского бота (миниапп `app.*`); без него Telegram-вход выключен |
| `RANDAMU_TELEGRAM_ADMIN_BOT_TOKEN` | = `RANDAMU_TELEGRAM_BOT_TOKEN` | Токен админского бота (миниапп `admin.*`) |
| `RANDAMU_TELEGRAM_ADMINS` | — | Telegram user id админов через запятую |
| `RANDAMU_MAX_ATTEMPTS` | `3` | Максимум попыток на запрос |
| `RANDAMU_MAX_BODY_BYTES` | `512MiB` | Лимит тела запроса |
| `RANDAMU_SPOOL_MEMORY_BYTES` | `8MiB` | Порог спулинга в память |
| `RANDAMU_KEY_COOLDOWN` | `60s` | Cooldown ключа после 403/429 |
| `RANDAMU_KEY_SHORT_COOLDOWN` | `10s` | Cooldown ключа после 5xx |
| `RANDAMU_UPSTREAM_TIMEOUT` | `10m` | Ожидание заголовков ответа апстрима |
| `RANDAMU_SHUTDOWN_TIMEOUT` | `30s` | Ожидание in-flight запросов |
| `RANDAMU_RATE_LIMIT_RPM` | `0` | Лимит запросов/мин на клиентский ключ (0 = выкл.) |
| `RANDAMU_AUDIT_BUFFER` | `4096` | Буфер очереди аудита |

## Admin API

Все эндпоинты требуют `Authorization: Bearer $RANDAMU_ADMIN_TOKEN`.
Ошибки возвращаются в формате `{"error":{"code":401,"message":"...","status":"UNAUTHENTICATED"}}`.

```bash
AUTH="Authorization: Bearer $RANDAMU_ADMIN_TOKEN"
BASE=http://localhost:8080

# Пользователь
curl -s -H "$AUTH" -X POST $BASE/admin/v1/users \
  -d '{"email":"dev@example.com","name":"Dev"}'

# Клиентский ключ (plaintext показывается один раз)
curl -s -H "$AUTH" -X POST $BASE/admin/v1/users/<USER_ID>/client-keys \
  -d '{"name":"laptop"}'

# Провайдеры. При старте уже есть gemini; OpenAI-совместимый создаётся так:
curl -s -H "$AUTH" -X POST $BASE/admin/v1/providers \
  -d '{"name":"groq","kind":"openai","base_url":"https://api.groq.com","path_prefix":"/openai/v1","description":"Groq"}'
curl -s -H "$AUTH" $BASE/admin/v1/providers
curl -s -H "$AUTH" -X PATCH $BASE/admin/v1/providers/<PROVIDER_ID> \
  -d '{"enabled":false,"base_url":"https://api.groq.com","description":"..."}'
curl -s -H "$AUTH" -X DELETE $BASE/admin/v1/providers/<PROVIDER_ID>

# Ключ провайдера в пул (шифруется перед записью)
curl -s -H "$AUTH" -X POST $BASE/admin/v1/upstream-keys \
  -d '{"provider_id":"<PROVIDER_ID>","api_key":"gsk_...","label":"team-key","owner_user_id":"<USER_ID>"}'

# Просмотр пула (только fingerprint, никогда не сам ключ); ?provider_id= фильтрует
curl -s -H "$AUTH" $BASE/admin/v1/upstream-keys

# Управление ключом
curl -s -H "$AUTH" -X POST $BASE/admin/v1/upstream-keys/<ID>/disable
curl -s -H "$AUTH" -X POST $BASE/admin/v1/upstream-keys/<ID>/enable
curl -s -H "$AUTH" -X DELETE $BASE/admin/v1/upstream-keys/<ID>

# Клиентские ключи (лимиты задаются при создании: rpm, rpd, daily_tokens, monthly_tokens)
curl -s -H "$AUTH" -X POST $BASE/admin/v1/users/<USER_ID>/client-keys \
  -d '{"name":"laptop","rpm":60,"rpd":1000,"daily_tokens":2000000,"monthly_tokens":20000000}'
curl -s -H "$AUTH" $BASE/admin/v1/client-keys
# Изменить лимиты (0 = без лимита)
curl -s -H "$AUTH" -X PATCH $BASE/admin/v1/client-keys/<ID> \
  -d '{"rpd":5000,"daily_tokens":0}'
# Расход ключа за сегодня/месяц относительно лимитов
curl -s -H "$AUTH" $BASE/admin/v1/client-keys/<ID>/usage
curl -s -H "$AUTH" -X DELETE $BASE/admin/v1/client-keys/<ID>

# Статистика и журнал запросов (?limit=&client_key_id=&provider_id=&status=&before_id=)
curl -s -H "$AUTH" $BASE/admin/v1/stats
curl -s -H "$AUTH" "$BASE/admin/v1/logs?limit=100&status=429"
```

Веб-панель доступна по адресу `/admin/`: она сама спросит admin-токен и работает через тот же
Admin API. Страница и статика отдаются без токена, секретов в ней нет; все данные — только через
`/admin/v1/*` с `Authorization: Bearer <admin token>`.

## Использование прокси

Клиент обращается к randamu теми же путями, что и к нативному API провайдера, но со своим
ключом `rnd_...`. Путь выбирает провайдера: `/openai/<provider>/...` уходит в
OpenAI-совместимый провайдер с этим именем (префикс отрезается), всё остальное — в Gemini.

```bash
# Gemini (нативный протокол)
curl -s http://localhost:8080/v1beta/models/gemini-2.5-pro:generateContent \
  -H "x-goog-api-key: rnd_..." \
  -H "Content-Type: application/json" \
  -d '{"contents":[{"parts":[{"text":"Привет"}]}]}'

# Groq через OpenAI-совместимый провайдер "groq"
curl -s http://localhost:8080/openai/groq/chat/completions \
  -H "Authorization: Bearer rnd_..." \
  -H "Content-Type: application/json" \
  -d '{"model":"llama-3.3-70b-versatile","messages":[{"role":"user","content":"Привет"}]}'
```

Для SDK достаточно поменять base URL на `http://localhost:8080` (Gemini SDK) или на
`http://localhost:8080/openai/groq` (OpenAI SDK) и API-ключ на `rnd_...`.
Ключ принимается в `x-goog-api-key`, `Authorization: Bearer`, query-параметрах `key` и `api_key`.

### Live API (WebSocket)

Live API проксируется тем же адресом: клиент подключается к randamu по пути `/ws/...`, ключ
передаётся в query-параметре `key` (так работают браузерные и Python-клиенты). randamu выполняет
handshake с одним из ключей пула, ретраит отклонения на других ключах и после `101` прозрачно
туннелирует фреймы.

```python
# pip install websockets
import asyncio, websockets

async def main():
    uri = "ws://localhost:8080/ws/google.ai.generativelanguage.v1beta.GenerativeService.BidiGenerateContent?key=rnd_..."
    async with websockets.connect(uri) as ws:
        await ws.send('{"setup":{"model":"models/gemini-2.5-flash-live"}}')
        print(await ws.recv())

asyncio.run(main())
```

## Как выбирается ключ

1. Запрос атомарно «забирает» здоровый ключ нужного провайдера: `status='active'`, cooldown истёк,
   ключ не исключён, сортировка по `last_used_at` (LRU) и числу ошибок.
2. При 429 ключ уходит в cooldown (не меньше `RANDAMU_KEY_COOLDOWN`, но с учётом
   `Retry-After`/`retryDelay` от апстрима). При 401 ключ помечается `invalid`. При 5xx —
   короткий cooldown. При 403/429/4xx/5xx запрос повторяется с другим ключом до
   `RANDAMU_MAX_ATTEMPTS`.
3. Ошибки 400/404 не считаются виной ключа и не влияют на пул.
4. Успешный ответ сбрасывает счётчик ошибок ключа.

## Security notes

- Ключи провайдеров шифруются AES-256-GCM до записи в БД; `RANDAMU_ENCRYPTION_KEY` живёт только в
  окружении. Храните его в секрет-менеджере, а не в git.
- Клиентские ключи `rnd_...` не хранятся в открытом виде: только SHA-256.
- Admin API защищён отдельным токеном; сравнение токенов constant-time.
- В аудит-лог не попадают query-строки и ключи, только путь, модель, статус и токены.
- Не публикуйте `/admin/` наружу: ставьте прокси за ingress/VPN с TLS.

## Ограничения

- WebSocket проксируется в режиме HTTP/1.1 Upgrade (как у Gemini Live API). Экспериментальный
  WebSocket поверх HTTP/2 (RFC 8441) не поддерживается.
- Sticky-маршрутизация покрывает `files`, `cachedContents`, `batches`, `tunedModels`.
  Операции над `operations/*` и остальные ресурсы к ключу не привязаны.
- В WebSocket аудит-запись пишется после закрытия сессии (с суммарными токенами и длительностью),
  а не при установке соединения.
- Файлы и тела запросов больше `RANDAMU_MAX_BODY_BYTES` отклоняются с 413.

## Разработка

```bash
make ui             # сборка клиента и консоли в internal/webui/dist
make build          # bin/randamu (админка встраивается в бинарник)
make test           # unit-тесты с -race
make db-up          # PostgreSQL в Docker
make test-integration  # e2e-тесты против реальной БД (TEST_DATABASE_URL)
make vet            # go vet
```

Клиент и миниапп пользователя — React + Vite в `web/`, админка — Nuxt UI в `web/dashboard/`.
Перед `npm run build` в `web/` выполните `npm ci && npm ci --prefix dashboard`. Сборка
кладётся в `internal/webui/dist` и встраивается в бинарник. Для разработки:
`cd web && npm ci && npm run dev` (проксирует `/admin/v1`, `/app/v1` и `/agent/v1` на `localhost:8080`).

Подборка бесплатных провайдеров инференса с суточными лимитами:
[docs/free-inference-providers.md](docs/free-inference-providers.md).

Структура:

```
cmd/randamu/          точка входа, wiring, graceful shutdown
internal/admin/       Admin REST API
internal/audit/       асинхронный batch-писатель аудита
internal/authkey/     генерация и хеширование клиентских ключей
internal/config/      конфигурация из окружения
internal/db/          пул PostgreSQL и встроенные миграции
internal/domain/      общие типы
internal/httpapi/     middleware, JSON-хелперы, rate limiter
internal/pool/        пул ключей провайдера: выбор, cooldown, sticky-файлы
internal/proxy/       реверс-прокси: спулинг тела, retry, стриминг, WebSocket-туннель
internal/registry/    маршрутизация пути запроса на провайдера (кэш на несколько секунд)
internal/store/       слой PostgreSQL
internal/e2e/         интеграционные тесты (нужна реальная БД)
internal/webui/       встроенные страницы (dist/ собирается Vite и не коммитится)
internal/userapi/     API миниаппа пользователя (/app/v1)
internal/tgauth/      проверка Telegram initData и сессионные токены
web/                  клиент React + Vite, консоль Nuxt UI в dashboard/
```
