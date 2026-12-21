# randomu

Корпоративный реверс-прокси для Gemini API. Пользователи сдают свои ключи Gemini, получают ключ
вида `rmu_...` от нашего API и работают только с ним, а randomu распределяет запросы по общему пулу
ключей, следит за их здоровьем и ведёт аудит.

```
 клиент (Gemini SDK / curl)
        │  x-goog-api-key: rmu_...
        ▼
 ┌─────────────────┐   1. аутентификация по SHA-256(key_hash)
 │     randomu     │   2. выбор ключа из пула (LRU + SKIP LOCKED)
 │   (Go, HTTP)    │   3. подмена ключа, retry при 429/401/403/5xx
 └────────┬────────┘   4. стриминг ответа клиенту без буферизации
          │             5. асинхронный аудит в request_log
          │  x-goog-api-key: <ключ из пула>
          ▼
 generativelanguage.googleapis.com     PostgreSQL (users, client_keys,
                                       gemini_keys, file_routes, request_log)
```

## Возможности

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
- Sticky-маршрутизация Files API: файл, загруженный ключом A, скачивается и удаляется тем же
  ключом A (иначе Gemini вернул бы 404, ведь файлы принадлежат проекту ключа).
- Входящий ключ никогда не уходит в Google: подменяется `x-goog-api-key`, `Authorization`
  и query-параметр `key`; при редиректах на другой хост секретные заголовки удаляются.
- Шифрование ключей Gemini на диске: AES-256-GCM, в базе только шифротекст и SHA-256
  fingerprint для дедупликации. Ключи randomu хранятся только в виде SHA-256 хеша.
- Асинхронный аудит запросов (токены, статус, задержка, попытки, модель, ключ) с batch-записью
  через `COPY`, не тормозящий прокси.
- Admin REST API, health/readiness эндпоинты, graceful shutdown, структурные JSON-логи,
  встроенные миграции с advisory lock, опциональный rate limit на клиентский ключ.

## Быстрый старт

```bash
# 1. База
docker compose up -d postgres

# 2. Приложение (миграции применятся сами)
export RANDOMU_DATABASE_URL='postgres://randomu:randomu@localhost:5432/randomu?sslmode=disable'
export RANDOMU_ADMIN_TOKEN="$(openssl rand -base64 32)"
export RANDOMU_ENCRYPTION_KEY="$(openssl rand -base64 32)"
go run ./cmd/randomu
```

Или всё вместе в Docker: `docker compose up --build`.

## Конфигурация

Все настройки задаются переменными окружения (см. `.env.example`):

| Переменная | По умолчанию | Назначение |
|---|---|---|
| `RANDOMU_ADDR` | `:8080` | Адрес HTTP-сервера |
| `RANDOMU_DATABASE_URL` | — | DSN PostgreSQL (обязательно) |
| `RANDOMU_ADMIN_TOKEN` | — | Bearer-токен Admin API (обязательно) |
| `RANDOMU_ENCRYPTION_KEY` | — | 32 байта hex/base64 для AES-256-GCM (обязательно) |
| `RANDOMU_UPSTREAM_BASE` | `https://generativelanguage.googleapis.com` | Базовый URL Gemini |
| `RANDOMU_LOG_LEVEL` | `info` | `debug`/`info`/`warn`/`error` |
| `RANDOMU_MAX_ATTEMPTS` | `3` | Максимум попыток на запрос |
| `RANDOMU_MAX_BODY_BYTES` | `512MiB` | Лимит тела запроса |
| `RANDOMU_SPOOL_MEMORY_BYTES` | `8MiB` | Порог спулинга в память |
| `RANDOMU_KEY_COOLDOWN` | `60s` | Cooldown ключа после 403/429 |
| `RANDOMU_KEY_SHORT_COOLDOWN` | `10s` | Cooldown ключа после 5xx |
| `RANDOMU_UPSTREAM_TIMEOUT` | `10m` | Ожидание заголовков ответа Gemini |
| `RANDOMU_SHUTDOWN_TIMEOUT` | `30s` | Ожидание in-flight запросов |
| `RANDOMU_RATE_LIMIT_RPM` | `0` | Лимит запросов/мин на клиентский ключ (0 = выкл.) |
| `RANDOMU_AUDIT_BUFFER` | `4096` | Буфер очереди аудита |

## Admin API

Все эндпоинты требуют `Authorization: Bearer $RANDOMU_ADMIN_TOKEN`.
Ошибки возвращаются в формате `{"error":{"code":401,"message":"...","status":"UNAUTHENTICATED"}}`.

```bash
AUTH="Authorization: Bearer $RANDOMU_ADMIN_TOKEN"
BASE=http://localhost:8080

# Пользователь
curl -s -H "$AUTH" -X POST $BASE/admin/v1/users \
  -d '{"email":"dev@example.com","name":"Dev"}'

# Клиентский ключ (plaintext показывается один раз)
curl -s -H "$AUTH" -X POST $BASE/admin/v1/users/<USER_ID>/client-keys \
  -d '{"name":"laptop"}'

# Ключ Gemini в пул (шифруется перед записью)
curl -s -H "$AUTH" -X POST $BASE/admin/v1/gemini-keys \
  -d '{"api_key":"AIza...","label":"team-key","owner_user_id":"<USER_ID>"}'

# Просмотр пула (только fingerprint, никогда не сам ключ)
curl -s -H "$AUTH" $BASE/admin/v1/gemini-keys

# Управление ключом
curl -s -H "$AUTH" -X POST $BASE/admin/v1/gemini-keys/<ID>/disable
curl -s -H "$AUTH" -X POST $BASE/admin/v1/gemini-keys/<ID>/enable
curl -s -H "$AUTH" -X DELETE $BASE/admin/v1/gemini-keys/<ID>

# Клиентские ключи и статистика
curl -s -H "$AUTH" $BASE/admin/v1/client-keys
curl -s -H "$AUTH" -X DELETE $BASE/admin/v1/client-keys/<ID>
curl -s -H "$AUTH" $BASE/admin/v1/stats
```

## Использование прокси

Клиент обращается к randomu теми же путями, что и к Gemini, но со своим ключом `rmu_...`:

```bash
curl -s http://localhost:8080/v1beta/models/gemini-2.5-pro:generateContent \
  -H "x-goog-api-key: rmu_..." \
  -H "Content-Type: application/json" \
  -d '{"contents":[{"parts":[{"text":"Привет"}]}]}'
```

Для SDK достаточно поменять base URL на `http://localhost:8080` и API-ключ на `rmu_...`.
Поддерживаются оба способа передачи ключа: `x-goog-api-key` и `Authorization: Bearer`.

### Live API (WebSocket)

Live API проксируется тем же адресом: клиент подключается к randomu по пути `/ws/...`, ключ
передаётся в query-параметре `key` (так работают браузерные и Python-клиенты). randomu выполняет
handshake с одним из ключей пула, ретраит отклонения на других ключах и после `101` прозрачно
туннелирует фреймы.

```python
# pip install websockets
import asyncio, websockets

async def main():
    uri = "ws://localhost:8080/ws/google.ai.generativelanguage.v1beta.GenerativeService.BidiGenerateContent?key=rmu_..."
    async with websockets.connect(uri) as ws:
        await ws.send('{"setup":{"model":"models/gemini-2.5-flash-live"}}')
        print(await ws.recv())

asyncio.run(main())
```

## Как выбирается ключ

1. Запрос атомарно «забирает» здоровый ключ: `status='active'`, cooldown истёк, ключ не
   исключён, сортировка по `last_used_at` (LRU) и числу ошибок.
2. При 429 ключ уходит в cooldown (не меньше `RANDOMU_KEY_COOLDOWN`, но с учётом
   `Retry-After`/`retryDelay` от Google). При 401 ключ помечается `invalid`. При 5xx —
   короткий cooldown. При 403/429/4xx/5xx запрос повторяется с другим ключом до
   `RANDOMU_MAX_ATTEMPTS`.
3. Ошибки 400/404 не считаются виной ключа и не влияют на пул.
4. Успешный ответ сбрасывает счётчик ошибок ключа.

## Security notes

- Ключи Gemini шифруются AES-256-GCM до записи в БД; `RANDOMU_ENCRYPTION_KEY` живёт только в
  окружении. Храните его в секрет-менеджере, а не в git.
- Клиентские ключи `rmu_...` не хранятся в открытом виде: только SHA-256.
- Admin API защищён отдельным токеном; сравнение токенов constant-time.
- В аудит-лог не попадают query-строки и ключи, только путь, модель, статус и токены.
- Не публикуйте `/admin/` наружу: ставьте прокси за ingress/VPN с TLS.

## Ограничения

- WebSocket проксируется в режиме HTTP/1.1 Upgrade (как у Gemini Live API). Экспериментальный
  WebSocket поверх HTTP/2 (RFC 8441) не поддерживается.
- Sticky-маршрутизация реализована для Files API. Остальные ресурсы, привязанные к проекту
  ключа (`cachedContents`, `batches`, `tunedModels`), при ротации ключей могут быть недоступны.
- Токены usage из аудита парсятся для JSON-ответов; для SSE-стрима и WebSocket сохраняются
  только статус, задержка и модель.
- Файлы и тела запросов больше `RANDOMU_MAX_BODY_BYTES` отклоняются с 413.

## Разработка

```bash
make build          # bin/randomu
make test           # unit-тесты с -race
make db-up          # PostgreSQL в Docker
make test-integration  # e2e-тесты против реальной БД (TEST_DATABASE_URL)
make vet            # go vet
```

Подборка бесплатных провайдеров инференса с суточными лимитами:
[docs/free-inference-providers.md](docs/free-inference-providers.md).

Структура:

```
cmd/randomu/          точка входа, wiring, graceful shutdown
internal/admin/       Admin REST API
internal/audit/       асинхронный batch-писатель аудита
internal/authkey/     генерация и хеширование клиентских ключей
internal/config/      конфигурация из окружения
internal/db/          пул PostgreSQL и встроенные миграции
internal/domain/      общие типы
internal/httpapi/     middleware, JSON-хелперы, rate limiter
internal/pool/        пул ключей Gemini: выбор, cooldown, sticky-файлы
internal/proxy/       реверс-прокси: спулинг тела, retry, стриминг, WebSocket-туннель
internal/store/       слой PostgreSQL
internal/e2e/         интеграционные тесты (нужна реальная БД)
```
