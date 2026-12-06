# DEFENSE — Лабораторна 4: CI блокує мердж, CD деплоїть на стейдж

> Чернетка нот для захисту; написана AI на прохання автора за аудитом і протоколами сесій, автор редагує й відповідає за текст. Попередні лабораторні: [DEFENSE-lab-1.md](DEFENSE-lab-1.md), [DEFENSE-lab-2.md](DEFENSE-lab-2.md), [DEFENSE-lab-3.md](DEFENSE-lab-3.md).

**Студент:** Рейль Єгор Володимирович, ІП-45 · **Проєкт:** RepoNotifier · **PR:** [#7](https://github.com/ReilEgor/GitHubRepoNotifier/pull/7) (робота), PR з аудитом — гілка `docs/task-4-audit` · **Стейдж:** https://stage.5-222-53-209.sslip.io

## Як використано AI

Claude Code у кількох сесіях.

| Що | Хто |
|---|---|
| Вимоги, етапи й критерії готовності кожного етапу | я, у першому повідомленні сесії |
| Специфікація доставки ([delivery.md](docs/spec/delivery.md), NFR-15…21) і ADR-0010…0015 | мій опис наміру; AI оформив і шукав прогалини, питання в чат з варіантами |
| Рішення з варіантів AI | я: приватні пакети GHCR з PAT; докази CD після мерджу; не робити Z2 на стейджі; Hetzner, pull-агент, Traefik, міграції в образі |
| Код: `check.sh commit-msg`, hooks, `Dockerfile`, підкоманди `run`/`migrate`/`serve`/`healthcheck`, `/readyz`, фонові міграції, Publish, `compose.yaml`, `agent.sh`, systemd | AI, я рев'ю PR #7 |
| Ruleset `main`, мердж, скріншоти, `docker login` на сервері, PAT | я |
| Встановлення стейджу по SSH, гілки з порушеннями, вимірювання простою, відкат | AI з мого дозволу |
| Аудит доставки і ця чернетка | AI, я перевіряю й правлю |

AI заборонено мержити; коміт і push — з мого дозволу. Помилки AI і як їх виправлено — у протоколі [ai/task-4/session-transcript.md](ai/task-4/session-transcript.md), додаток Б. Найважливіша: демо-PR з порушеннями спершу відкрито в гілку завдання, а не в `main`, тож ruleset на них не діяв — виявлено в аудиті й переведено на PR у `main`.

## Що реалізовано

### CI і політика мерджу

| Перевірка | Job | Ціль |
|---|---|---|
| стиль, лінт, межі шарів, правила міграцій | Linting | `make fmt-check lint arch migrations-check` |
| збірка | Build | `make build` |
| формат комітів і заголовка PR | Commit Messages | `scripts/check.sh commits` |
| образи збираються | Docker Images | `make images` (без push) |
| модульні, інтеграційні, згенерований код, smoke, E2E, покриття ≥ 80% | по job-у на кожну | `make unit`, `test-integration`, `generate-check`, `smoke`, `e2e`, `cover` |
| мутації | Mutation Testing | лише звіт, не блокує |

Ruleset `main`: лише через PR; усі 10 job-ів, крім Mutation Testing і Publish, обов'язкові; гілка має бути актуальною; без обходу навіть для власника; force push і видалення заборонено; merge commit або squash. Ті самі перевірки локально запускають hooks `pre-commit`, `commit-msg`, `pre-push` ([ADR-0004](docs/adr/0004-checks-in-one-script-run-by-hooks-and-ci.md), [ADR-0015](docs/adr/0015-commit-messages-checked-in-check-script.md)).

### CD

```
мердж у main → CI → Publish: ghcr.io/reilegor/reponotifier-<сервіс>:<sha> і :main
сервер: systemd timer раз на хвилину → agent.sh → новий :main? → blue-green → /version = sha
```

- Один `Dockerfile` на distroless, SHA вшито через `-ldflags`; `/version` повертає коміт збірки.
- Контейнер стартує командою `run`: блокуючі міграції, потім сервер. `HEALTHCHECK` = `/readyz` (міграції застосовано, PostgreSQL і Redis відповідають).
- Агент піднімає нову копію поруч зі старою; Traefik шле запити лише на `healthy`; стару зупиняє після готовності нової, нову прибирає, якщо за 5 хв не готова.
- Фонові міграції (індекси `CONCURRENTLY`, оновлення даних) — після перемикання окремим контейнером.
- Відкат: `PIN_SHA=<sha>` у `.env` на сервері.

## Межі доступу CI

- У репозиторії **0 секретів**; у workflow єдине звернення — `secrets.GITHUB_TOKEN` для запису в GHCR.
- CI не має ні адреси, ні ключа сервера, ні рядків підключення до баз: сервер сам забирає образ ([ADR-0011](docs/adr/0011-staging-pulls-new-images-from-ghcr.md)).
- Міграції застосовує образ на сервері, тим самим механізмом, що буде на prod ([ADR-0013](docs/adr/0013-migrations-run-from-the-service-image-on-start.md)).
- Ззовні відкриті лише 80/443 (Traefik) і 22 з моєї адреси; 5432, 6379 і внутрішні порти сервісів закриті — перевірено ззовні.

## Чому такі інструменти

| Рішення | Чому | Відкинуто |
|---|---|---|
| VPS у Hetzner Cloud ([ADR-0010](docs/adr/0010-host-staging-on-a-hetzner-cloud-vps.md)) | усе на одній машині в Compose без засинання; сервер сам забирає образ; хотів сам налаштувати сервер, proxy й деплой | DigitalOcean, Render/Railway, Cloud Run |
| Власний агент опитує GHCR ([ADR-0011](docs/adr/0011-staging-pulls-new-images-from-ghcr.md)) | у GitHub немає секретів сервера, не потрібен відкритий порт, порівнює стан, а не ловить подію | watchtower, webhook, SSH з Actions |
| Traefik + healthcheck ([ADR-0012](docs/adr/0012-blue-green-switch-through-traefik-health-checks.md)) | маршрут лише на `healthy`, перемикання за мітками, TLS сам | Caddy/nginx з ручним upstream, `docker rollout` |
| Міграції в бінарнику ([ADR-0013](docs/adr/0013-migrations-run-from-the-service-image-on-start.md)) | образ несе свою схему; однаково на будь-якому середовищі; CI бази не бачить | міграції кроком CI, окремий контейнер `migrate/migrate` |
| Блокуючі й фонові міграції ([ADR-0014](docs/adr/0014-migrations-split-into-blocking-and-background.md)) | старт не залежить від розміру таблиць, нема циклу «таймаут → рестарт»; відкат безпечний (expand/contract) | одна послідовність з довгим таймаутом |
| Формат комітів у `check.sh` ([ADR-0015](docs/adr/0015-commit-messages-checked-in-check-script.md)) | той самий скрипт у hook і CI, наші типи й області, без нових залежностей | `commitlint`, action на заголовок PR |

## Докази

Повністю — [docs/audit-task-4.md](docs/audit-task-4.md).

| Що | Результат |
|---|---|
| CI блокує брудний PR | 8 PR з порушеннями (#15–#22: стиль, лінт, межі шарів, збірка, тест, міграція, коміт, згенерований код) — червоні, merge заблоковано; чистий #14 — «Ready to merge» |
| Обхід | push у `main` → `GH013`; зміна заголовка PR після зеленого прогону → CI перезапустився й упав |
| Знахідка | спершу ruleset не вимагав Linting, E2E і Coverage: PR зі стилем і лінтом можна було змержити. Виправлено під час аудиту |
| CD | PR #23: мердж 17:29:43 → нова версія на стейджі 17:35:00, **5 хв 17 с**, без ручних дій |
| Без простою | 760 запитів ззовні під час деплою, відкату й повернення — **0 помилок** |
| Фонова міграція | трафік перемкнуто о 17:35:06, індекс створено о 17:35:14 |
| Відкат | `PIN_SHA` → попередня версія за 27 с, без помилок |

## Як відтворити

```sh
make setup        # інструменти й hooks
make check        # те, що запускають hooks, без Docker
make images       # образи, як job Docker Images
curl https://stage.5-222-53-209.sslip.io/version
curl https://stage.5-222-53-209.sslip.io/readyz
```

Сервер: [deploy/staging/README.md](deploy/staging/README.md) — встановлення, журнал агента, відкат, ручне зняття `dirty`.

## Обмеження

- **Невдала міграція на стейджі (Z2) не показана**: вимагала б навмисно зламаного коміту в `main`. Перевірено лише на локальному Docker під час розробки агента.
- **`pre-push` перевіряє робочу теку**, а не коміти, що пушаться; ловить CI.
- **Файли деплою** (`compose.yaml`, `agent.sh`, юніти systemd) потрапляють на сервер вручну; CD оновлює лише образи.
- **Стейдж — одна машина**, без бекапів баз; prod не існує, вимога до нього — той самий образ і механізм.
- **ADR-0013** досі описує entrypoint `migrate && exec serve`, а реалізовано підкоманду `run` (образ без shell); ADR-0010 має заглушку міста дата-центру.
- **Actions на Node.js 20**, GitHub попереджає про вилучення.
