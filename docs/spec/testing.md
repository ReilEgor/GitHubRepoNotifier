# Тестування

Частина специфікації; короткий огляд і критерії прийняття — у [spec.md](../../spec.md). Рішення про інструменти — [ADR-0009](../adr/0009-behavior-tests-mutation-and-e2e.md), перелік змін і вимірювань — [testing-changes.md](../testing-changes.md).

Документ описує, як перевіряється система, і задає критерії NFR-10…NFR-14. Формулювання «що саме тест перевіряє» наведено для кожного рівня; код тестів звіряють із цим документом, а не навпаки.

## Принципи

| Принцип | Наслідок |
|---|---|
| Тест описує поведінку, яку бачить користувач або сусідній сервіс | рефакторинг не ламає тестів; тест не знає про внутрішні структури |
| Основний упор — на інтеграційні тести й E2E | PostgreSQL і Redis справжні (Testcontainers); модульні тести лишаються для чистої логіки та порогових випадків |
| Покриття — підказка, а не мета | якість тестів міряють мутації й аудит, а не відсоток |
| Усе запускається через `scripts/check.sh` | локально, у hooks і в CI виконується один і той самий код ([ADR-0004](../adr/0004-checks-in-one-script-run-by-hooks-and-ci.md)) |
| Hooks швидкі й без Docker | у hooks лише `fmt-check`, `lint`, `arch`, `unit`, `build`; `cover`, `mutation`, `e2e` — окремі цілі й job у CI |

## Рівні

| Рівень | Що перевіряє | Середовище | Ціль |
|---|---|---|---|
| Unit | чиста логіка, межі й помилки: `ratelimit`, перекладання помилок у коди, клієнт GitHub | без Docker; `miniredis`, `httptest` | `make unit` |
| Інтеграційні `subscription` | шлях користувача через HTTP, автентифікація, обмеження частоти, транзакції й outbox | PostgreSQL і Redis у Testcontainers | `make test-integration` |
| Інтеграційні `tracking` | gRPC → use case → PostgreSQL → клієнт GitHub → кеш Redis проти фейкового GitHub | PostgreSQL і Redis у Testcontainers | `make test-integration` |
| E2E | уся система через публічне API, стан баз, кількість звернень до GitHub | Docker Compose, Node.js, Playwright (режим API) | `make e2e` |
| Покриття | відсоток операторів на пакет і на модуль | модульні + інтеграційні | `make cover`, `make cover-unit` |
| Мутації | чи ловлять модульні тести зміну коду | лише модульні тести пакета | `make mutation` |
| Smoke | система стартує, `/health` і `/version` | Docker Compose, лише в CI | `make smoke` |

## Покриття

- Один профіль на модуль із `-coverpkg=./...`: пакет покритий, якщо його виконує будь-який тест, а не лише власні.
- Не рахуються: генерований код, `cmd/`, допоміжні пакети тестів (`pgtest`, `redistest`).
- Звіт — таблиця «пакет → % операторів» і підсумок модуля; профілі лежать у `reports/coverage/`.
- Поріг задається `COVER_MIN`; модулі, що його мають досягати, — `COVER_GATED`. У CI: `COVER_MIN=80`, `COVER_GATED="services/subscription services/tracking libs/githubclient"`. `shared` вимірюється без порога.
- Покриття гілок Go не вимірює. Гілки перевіряють мутації (`CONDITIONALS_*`, `INVERT_LOGICAL`).

## Мутації

| Параметр | Значення |
|---|---|
| Інструмент | `gremlins` `v0.6.0` |
| Мутатори | типові (`CONDITIONALS_BOUNDARY`, `CONDITIONALS_NEGATION`, `ARITHMETIC_BASE`, `INCREMENT_DECREMENT`, `INVERT_NEGATIVES`) і додані `INVERT_LOGICAL`, `INVERT_LOOPCTRL`, `INVERT_ASSIGNMENTS` |
| Цілі | `subscription`: `infrastructure/ratelimit`, `usecase`, `transport/http`, `transport/http/middleware`; `tracking`: `usecase`, `transport/grpc`; `libs/githubclient` |
| Запуск | один воркер, `--timeout-coefficient 20`, без `-i` (інтеграційні тести в мутації не входять) |
| Звіти | `reports/mutation/*.json`, артефакт job `mutation` |
| Поріг | `MUTATION_MIN_EFFICACY` за замовчуванням `0`: лише звіт, прогін не падає |

Цілі задано окремими пакетами, а не шаблоном `./pkg/...`: у `gremlins` `v0.6.0` шаблон закінчується `nil pointer`.

Вцілілий мутант розбирають уручну: клас «тест слабкий», «мутант еквівалентний» або «помилка інструмента». Відсутність вцілілих не означає повної якості: набір мутаторів не видаляє виклики й не підміняє значення, що повертаються.

## E2E

| Частина | Опис |
|---|---|
| Інструмент | Playwright у режимі API; тести веб-сторінки (тег `@browser`) — у Chromium, окремою ціллю `make e2e-web` поза CI |
| Стек | той самий, що в `smoke` (`stack_up`), плюс фейковий GitHub `e2e/fake-github.mjs` |
| Фейковий GitHub | окремий процес, рахує звернення; `tracking` ходить справжнім клієнтом з ретраями, circuit breaker і кешем |
| Стан | тести читають токени й рядки з баз, бо токен надходить лише в листі |
| Обмеження частоти | `RATE_LIMIT=5-M`, `TRUSTED_PROXIES=127.0.0.1`: кожен тест має власну «адресу» через `X-Forwarded-For`; дефолтну конфігурацію перевіряє `smoke` |

Файли: `e2e/tests/journey.spec.ts` (шлях підписника, повторна підписка, паралельні запити), `e2e/tests/errors.spec.ts` (коди помилок), `e2e/tests/ratelimit.spec.ts` (`429`, неавтентифікований потік, `/health`), `e2e/tests/web.spec.ts` (веб-сторінка в браузері, лише `make e2e-web`).

Тести веб-сторінки не входять у `make e2e` і в CI: їм потрібен Chromium, а сторінка лише викликає те саме API, яке `make e2e` уже перевіряє. Їх запускає окрема ціль `make e2e-web`.

## Відображення критеріїв на тести

| Критерій | Де перевіряється |
|---|---|
| FR-1, FR-2 | інтеграційні `subscription` (`journey_test.go`), інтеграційні `tracking` (`registration_test.go`), `e2e/tests/journey.spec.ts`, `e2e/tests/errors.spec.ts` |
| FR-4, FR-7 | інтеграційні `subscription`, `e2e/tests/journey.spec.ts`; два паралельні `unsubscribe` з одним токеном дають одну `200` і одну `404` |
| NFR-5 | `ratelimit_test.go` (завислий Redis), інтеграційні `tracking` (усі збої GitHub, circuit breaker) |
| NFR-6 | інтеграційні `tracking` (кеш), `e2e/tests/journey.spec.ts` (GitHub питають один раз) |
| NFR-10 | `make cover` у job `coverage` |
| NFR-11 | `make mutation` у job `mutation` |
| FR-9 | `e2e/tests/web.spec.ts` через `make e2e-web` (поза CI), `web_test.go` |
| NFR-12 | `make e2e` у job `e2e` |
| NFR-13 | `ratelimit_test.go`, `router_test.go`, інтеграційні `subscription` (рахунок на викликача, відновлення після вікна, fail-open), `e2e/tests/ratelimit.spec.ts` |
| NFR-14 | `make unit`, `make test-integration`, `make smoke` у CI |
| NFR-25 | `make arch`: `.go-arch-lint.yml` бібліотеки і перевірка `go list -m all`; модульні тести бібліотеки з `httptest` і кешем у пам'яті, `New` без `Doer` чи `Logger`; тест адаптера `tracking` перекладає кожну помилку бібліотеки |

## Обмежувач частоти

Критерії NFR-13 вводять поведінку, яку тести зафіксували й виправили в коді:

| Властивість | Вимога | Чим забезпечується |
|---|---|---|
| Атомарність | лічильник і його TTL встановлюються одним кроком; збій між ними не лишає ключа без терміну дії | Lua-скрипт `incrWithTTL` в `ratelimit.go`: `INCR`, а за `n == 1` або `PTTL < 0` — `PEXPIRE` |
| Тайм-аут | завислий Redis затримує запит не довше `redisTimeout` (200 мс), а не читальний тайм-аут клієнта | `ratelimit.NewClient` вмикає `ContextTimeoutEnabled: true`; те саме в кеші `tracking` |
| Fail-open | Redis недоступний — запит пропускається, у лог іде `Warn` ([errors.md](errors.md)) | `Allow` повертає помилку, middleware її не перетворює на `429` |
| Адреса викликача | за замовчуванням проксі не довіряються: `X-Forwarded-For` ігнорується | `TRUSTED_PROXIES` порожній; `router_test.go` |
| Вікно | повторний запит не подовжує вікно | тест «вікно не подовжується повторним запитом» |

## Відомі межі

Те, чого рівні тестів не покривають. Перелік ведеться чесно, щоб аудит починався з нього, а не з відсотка.

| Межа | Причина |
|---|---|
| Інтеграційні тести не входять у мутації | `gremlins -i` запускає весь набір на кожен мутант; з Docker це години |
| `gremlins` не видаляє виклики й не підміняє значення, що повертаються | вузький набір мутаторів; альтернатива `go-mutesting` гірше працює з workspace |
| Пара `confirm` + `unsubscribe` з одним токеном не перевіряється на гонку | є лише два паралельні `unsubscribe`; опис — [errors.md](errors.md) |
| У `tracking` немає окремого тесту, що кеш Redis поважає тайм-аут | виправлення є (`ContextTimeoutEnabled`), тесту — ні |
| `shared/infrastructure/httpserver`, `shared/config` — 0% | без власних тестів; запускаються через `smoke` |
| Події в outbox E2E не перевіряє | брокера ще немає ([scenarios.md](scenarios.md)); це робить інтеграційний рівень |
| Модульні тести `ratelimit` слухають loopback-порт | свідоме відхилення від [code-style.md](../../standards/code-style.md) §14: завислий Redis інакше не відтворити |

## Як відтворити

```sh
make setup            # gremlins та інші інструменти
make unit             # швидкі тести, без Docker
make cover-unit       # покриття без Docker
make cover            # покриття з інтеграційними (Docker)
make test-integration
make e2e              # Docker і Node.js; звіт у e2e/playwright-report
make e2e-web          # тести веб-сторінки в Chromium, поза CI
make mutation         # звіти в reports/mutation/*.json
```

На Windows запускати з Git Bash. Для Testcontainers скрипт сам вимикає Ryuk.
