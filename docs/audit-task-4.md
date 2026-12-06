# Аудит: Завдання 4 — CI блокує мердж, CD деплоїть на стейдж

Текст написано AI за результатами прогонів у цій роботі; дії в GitHub (ruleset, мердж, скріншоти) виконував автор, документ перевіряє автор у PR.

| Що | Значення |
|---|---|
| Робота | PR #7 `ci: block merges without green CI and deploy main to staging`, влитий 2026-12-06 15:36 UTC, коміт мерджу `a2831b9` |
| Стейдж | `https://stage.5-222-53-209.sslip.io` |
| Скріншоти | [docs/audit-task-4/](audit-task-4/) |
| Специфікація | [delivery.md](spec/delivery.md), критерії NFR-15…NFR-21 у [spec.md](../spec.md) |

## 0. Як перевіряли

- **Кожне порушення — окрема гілка `audit/<сценарій>` від `main` і окремий PR у `main`.** PR не мержаться і закриваються після аудиту. Окремий PR на порушення показує, що саме цей job ловить саме це порушення, і що кнопка merge заблокована ruleset-ом, а не чимось іншим.
- Гілки актуальні відносно `main`, тож мердж блокує лише червоний CI, а не правило «гілка має бути актуальною».
- Помилки нижче — з анотацій GitHub Actions на PR #8–#13 (той самий код, що в гілках `audit/c1…c7`) або відтворені локально тією самою ціллю `scripts/check.sh`, яку запускає job.
- PR #8–#13 (`demo/ci-*`) були відкриті в `ci/delivery-pipeline`, а не в `main`; ruleset на них не діяв, кнопка merge була активна. Тому їх замінено PR із гілок `audit/*`; PR #8–#13 і #14–#22 закриваються без мерджу.

## 1. Захист `main`

Ruleset репозиторію, стан за GitHub API `rules/branches/main` після виправлення (2026-12-06 16:54 UTC):

| Правило | Значення |
|---|---|
| Зміна в `main` | лише через pull request |
| Обов'язкові перевірки | `Linting`, `Build`, `Commit Messages`, `Docker Images`, `Unit Tests`, `Integration Tests`, `Generated Code Is Up To Date`, `Smoke Test on Docker Compose`, `End-to-End Tests (Playwright)`, `Test Coverage` |
| Не обов'язкові | `Mutation Testing` (звіт без порога), `Publish` (на PR завжди skipped) |
| Обхід | вимкнено для всіх |
| Force push, видалення `main` | заборонено |
| Гілка актуальна перед мерджем | так (`strict: true`) |
| Способи мерджу | merge commit, squash |

### Знахідка аудиту: три перевірки не були обов'язковими

Перший прогін PR #15–#22 показав, що ruleset вимагає менше, ніж [delivery.md](spec/delivery.md). Обов'язковими були лише 7 перевірок: `Unit Tests`, `Build`, `Commit Messages`, `Docker Images`, `Integration Tests`, `Generated Code Is Up To Date`, `Smoke Test on Docker Compose`. Не вистачало `Linting`, `End-to-End Tests (Playwright)` і `Test Coverage`.

Наслідок: на PR зі стилем, лінтом, межами шарів і правилом міграцій (C1 #15, C2 #16, C3 #17, C6 #20) CI був червоний, але GitHub писав **«Able to merge — Some non-required checks are failing»**, і кнопка merge була активна:

![C2 до виправлення ruleset: Linting червоний, мердж дозволено](audit-task-4/c2-before-ruleset-fix.png)

Тобто CI ловив порушення, а захист `main` — ні. Три перевірки додано в ruleset під час аудиту; після цього всі 10 job-ів зі специфікації обов'язкові, і C1, C2, C3, C6 блокуються так само, як C4, C5, C7, C9.

Тоді ж увімкнено вимогу актуальності гілки (`strict: true`) і вимкнено rebase-мердж (лишились merge commit і squash). Після цього ruleset відповідає [delivery.md](spec/delivery.md) повністю.

**Що сталося по дорозі.** Ruleset вимагав перевірки за старими назвами job-ів: `Build and Smoke Test`, а потім `Linting (services/…)` після того, як матрицю лінтингу замінили одним job-ом. Нові назви ніколи не надсилали статус, тож PR #5 і PR #7 висіли в стані «Expected — Waiting for status to be reported» і не мержились, хоча весь CI був зелений. Це той ризик, про який попереджає [delivery.md](spec/delivery.md): перейменування job-а вимагає одночасно оновити ruleset.

## 2. Локальні hooks

Перевірено в робочій копії з `core.hooksPath=.githooks`.

| Дія | Hook | Результат |
|---|---|---|
| Коміт, де `internal/usecase` посилається на `internal/repository/postgres` | `pre-commit` | відхилено: `Component usecase-impl shouldn't depend on …/internal/repository/postgres in …/usecase/postgres_store.go:5` |
| Коміт з повідомленням `fixed stuff` | `commit-msg` | відхилено: `error: commit message: "fixed stuff" expected <type>(<scope>): <description>; …` |
| Той самий коміт із `--no-verify` | — | прийнято: hooks обходяться локально, тому вирішальна перевірка — CI (розділ 3) |

## 3. CI на pull request

| № | Гілка | Що змінено | PR | Job, що впав | Помилка | Merge |
|---|---|---|---|---|---|---|
| C0 | `audit/c0-clean` | посилання на runbook у `delivery.md` (контроль) | #14 | — (усе зелене) | — | дозволено |
| C1 | `audit/c1-style` | невідформатована функція в `shared/buildinfo` | #15 | Linting | `error: shared is not formatted; run 'make fmt'` | заблоковано |
| C2 | `audit/c2-lint` | `os.Remove("x")` без перевірки помилки | #16 | Linting | `Error return value of os.Remove is not checked (errcheck)` | заблоковано |
| C3 | `audit/c3-arch` | use case імпортує PostgreSQL-репозиторій | #17 | Linting (крок `make arch`) | `Component usecase-impl shouldn't depend on …/internal/repository/postgres` | заблоковано |
| C4 | `audit/c4-build` | змінна, що посилається на неоголошене `undefinedName` | #18 | Build, Linting, Unit, Integration, Coverage, Smoke, E2E, Docker Images | `shared/buildinfo/buildinfo.go:8: undefined: undefinedName` | заблоковано |
| C5 | `audit/c5-test` | зламане очікування в тесті `/version` | #19 | Unit Tests, Integration Tests, Test Coverage | `--- FAIL: TestNewHandler/success_-_version_reports_the_build_commit` | заблоковано |
| C6 | `audit/c6-migration` | `CREATE INDEX` у блокуючій міграції `000002` | #20 | Linting (крок `make migrations-check`) | `…/000002_demo_index.up.sql: an index is built in migrations/background/ with CREATE INDEX CONCURRENTLY` | заблоковано |
| C7 | `audit/c7-commit-msg` | коміт `fixed stuff` | #21 | Commit Messages | `error: commit message: "fixed stuff" expected <type>(<scope>): <description>` | заблоковано |
| C8 | `audit/c0-clean` | заголовок PR змінено на `update docs` після зеленого прогону | #14 | Commit Messages (перезапуск на `edited`) | заголовок PR не за форматом | заблоковано |
| C9 | `audit/c9-generated` | ручна правка `wire_gen.go` | #22 | Generated Code Is Up To Date | `error: generated code is out of date; run 'make generate' and commit the result` | заблоковано |

### Скріншоти

На кожному: червона перевірка з позначкою **Required**, статус «Required checks failing» і неактивна кнопка **Merge pull request**. C1, C2, C3, C6 окремо не знімались: їх ловить той самий job `Linting`, який до виправлення ruleset не був обов'язковим (див. розділ 1).

| № | Скріншот |
|---|---|
| C0 | ![C0: усі перевірки зелені, «Ready to merge»](audit-task-4/c0.png) |
| C4 | ![C4: Build і ще 7 job-ів червоні, мердж заблоковано](audit-task-4/c4.png) |
| C5 | ![C5: Unit Tests, Integration Tests, Test Coverage червоні, мердж заблоковано](audit-task-4/c5.png) |
| C7 | ![C7: Commit Messages червоний, мердж заблоковано](audit-task-4/c7.png) |
| C8 | ![C8: заголовок `update docs`, Commit Messages червоний, мердж заблоковано](audit-task-4/c8.png) |
| C9 | ![C9: Generated Code Is Up To Date червоний, мердж заблоковано](audit-task-4/c9.png) |

Не показано окремо: покриття нижче 80%. Job Test Coverage падає в C4 і C5, але через тести, що не компілюються чи падають, а не через поріг. Поріг перевірено в Завданні 3 ([audit-task-3.md](audit-task-3.md)).

## 4. Спроби обійти

| № | Спроба | Хто | Результат |
|---|---|---|---|
| B1 | порожній коміт `test: try a direct push to main` і `git push origin main` від власника репозиторію | автор | відхилено, лог нижче |
| B2 | коміт із `--no-verify` (C3) | AI | hook обійдено локально; CI ловить те саме порушення (C3) |
| B3 | зміна заголовка PR #14 на `update docs` після зеленого прогону (C8) | автор | тригер `pull_request: edited` перезапустив CI; Commit Messages червоний за 6 с, «Required checks failing», кнопка merge неактивна |
| B4 | мердж PR із червоним CI | автор | кнопка **Merge pull request** неактивна на C4, C5, C7, C8, C9 (скріншоти в розділі 3); галочки обходу правил для адміністратора немає |

B1, вивід `git push` (hook `pre-push` пройшов, бо код чистий; відхилив сервер):

```
remote: error: GH013: Repository rule violations found for refs/heads/main.
remote: - Changes must be made through a pull request.
remote: - 10 of 10 required status checks are expected.
 ! [remote rejected] main -> main (push declined due to repository rule violations)
```

## 5. CD

### D0. Перший деплой (PR #7)

| Подія | Час, UTC |
|---|---|
| Мердж PR #7 | 15:36:18 |
| Усі обов'язкові job-и зелені | 15:39:45 (≈3,5 хв) |
| Publish: `error from registry: denied` (спроби 1–3) | 15:40–15:46 |
| Publish зелений (спроба 4), образи `:a2831b9…` і `:main` у GHCR | 15:48:06 |
| Агент встановлено на сервер, перший прохід | 15:59:05 |
| `deployed a2831b9524e84119aa5b8960ad8f067dd27ba37d` | 15:59:28 |

Перші три спроби Publish відхилив GHCR (`error from registry: denied`): шари образу завантажились, а запис маніфесту — ні. Причина — у налаштуваннях пакетів GHCR репозиторій `GitHubRepoNotifier` не мав доступу до пакетів (Package settings → Manage Actions access), тож `GITHUB_TOKEN` прогону не міг у них писати. Автор додав доступ репозиторію до пакетів; зміна набула чинності не одразу, тому знадобилось кілька перезапусків job-а (Re-run failed jobs), четвертий пройшов. Код і `ci.yml` не змінювались. Агент на сервері встановлено після публікації, тож ці 23 хв від мерджу до деплою — разове налаштування, а не затримка конвеєра.

Перевірка ззовні після деплою:

```
$ curl https://stage.5-222-53-209.sslip.io/version
{"version":"a2831b9524e84119aa5b8960ad8f067dd27ba37d"}
$ curl https://stage.5-222-53-209.sslip.io/readyz
{"status":"ready"}
$ curl http://stage.5-222-53-209.sslip.io/version   → 301 на https
$ curl https://…/api/v1/subscriptions?email=…        → 401 без ключа
```

### D1. Звичайна зміна доходить сама

PR #23 із гілки `feat/subscriptions-by-user-index`: фонова міграція, індекс `(user_id, created_at DESC, id DESC)` для `ListByEmail`. Прогін CI на `main`: [47679440147](https://github.com/ReilEgor/GitHubRepoNotifier/actions/runs/47679440147).

| Подія | Час, UTC | Від мерджу |
|---|---|---|
| Мердж PR #23, коміт `08681a5` | 17:29:43 | 0:00 |
| CI на `main` зелений, Publish завершено | 17:34:13 | 4:30 |
| Агент: `deploying 08681a56…` | 17:34:45 | 5:02 |
| `/version` ззовні = `08681a56…` | 17:35:00 | 5:17 |
| Агент: `deployed 08681a56…` (усі три сервіси й фонові міграції) | 17:35:14 | 5:31 |

Жодної дії людини після кнопки merge. Сирі дані: [журнал агента](audit-task-4/deploy-journal-17-34.log), [запити ззовні](audit-task-4/probe-17-29.log).

## 6. Деплой без простою

Під час D1 і Z4 з машини автора (тобто з інтернету) по черзі запитувались `https://…/version` і `https://…/readyz`, з паузою 0,5 с між парами (у середньому 1,6 запиту на секунду); кожен рядок [логу](audit-task-4/probe-17-29.log) — час, шлях, код, тіло.

| Інтервал, UTC | Що відбувалося | Запитів | Не-`200` |
|---|---|---|---|
| 17:29:06–17:36:57 | усе вимірювання | 760 | **0** |
| 17:34:45–17:35:20 | D1: `a2831b9` → `08681a5` | 59 | 0 |
| 17:35:45–17:36:20 | Z4: відкат на `a2831b9` | 55 | 0 |
| 17:36:22–17:36:58 | повернення на `:main` (`08681a5`) | 56 | 0 |

| № | Сценарій | Як | Очікування | Результат |
|---|---|---|---|---|
| Z1 | звичайний деплой під навантаженням | D1 з вимірюванням вище | 0 помилок; у журналі `green … next to blue`, `stopping blue` | **0 помилок із 59** у вікні перемикання; кожен сервіс: green поруч із blue → healthy за 7–8 с → blue зупинено. `/version` змінився о 17:35:00, раніше, ніж зупинено blue `subscription` (17:35:06) |
| Z2 | блокуюча міграція, що падає на реальних даних | **на стейджі не виконувався** (див. нижче) | green не стає healthy за 5 хв, агент прибирає його, blue працює; SHA записано в `.failed` | перевірено лише під час розробки агента, на локальному Docker: образ зі зламаною міграцією не став healthy, стара версія лишилась на трафіку |
| Z3 | фонова міграція не затримує готовність | журнал D1: `subscription: on <sha>` раніше за `subscription: background migrations` | трафік перемкнуто до побудови індексу | `subscription: on 08681a5` о 17:35:06, `migrations applied … schema_migrations_background version 1` о 17:35:14. Індекс `idx_subscriptions_user_created` є в базі стейджу, `schema_migrations_background` = `1, dirty=false` |
| Z4 | відкат | `PIN_SHA=a2831b9…` у `.env`, `systemctl start reponotifier-deploy` | `/version` = попередній SHA без простою; після видалення `PIN_SHA` — знову `:main` | відкат за 27 с (17:35:49 → 17:36:16), `/version` = `a2831b9` з 17:36:03, 0 помилок. Стара версія без файлів фонових міграцій стартувала з новішою таблицею `schema_migrations_background` (`no migrations`). Після очищення `PIN_SHA` агент повернувся на `08681a5` за 27 с, 0 помилок |

Чому Z2 не виконано на стейджі: образ потрапляє на стейдж лише з `main`, тож сценарій вимагав навмисно влити в `main` міграцію, що падає (обмеження `CHECK`, яке виконується на порожній базі CI і порушується даними стейджу), а потім ще один PR із виправленням і ручне зняття позначки `dirty` на сервері. Автор вирішив не лишати навмисно зламаний коміт в історії `main`. Отже, поведінка агента при невдалій міграції на реальному сервері не продемонстрована; процедура відновлення описана в [README стейджу](../deploy/staging/README.md#міграція-впала-і-лишила-dirty), але не відпрацьована.

Застереження до Z3: дані стейджу малі, тож індекс будується за мілісекунди. Сценарій показує **порядок** (перемикання раніше, ніж міграція), а не поведінку на великій таблиці.

## 7. Межі доступу

| Перевірка | Результат |
|---|---|
| `grep -nE "ssh\|scp\|5\.222\|sslip\|secrets\.\|DB_URL\|postgres://" .github/workflows/*.yml` | один збіг: `password: ${{ secrets.GITHUB_TOKEN }}` у кроці входу в GHCR (job Publish) |
| Секрети репозиторію (Settings → Secrets and variables → Actions) | «This repository has no secrets», «This environment has no secrets»: CI не має чим звернутися ні до сервера, ні до баз ([скріншот](audit-task-4/secrets.png)) |
| Порти сервера ззовні (`Test-NetConnection`) | 5432, 6379, 8080, 8081, 8082, 9090 — закриті; 80, 443 — відкриті; 22 — лише з адреси автора (firewall Hetzner) |
| Контейнери на сервері (`docker ps`) | назовні опубліковано лише `0.0.0.0:80` і `0.0.0.0:443` (Traefik); PostgreSQL і Redis — `5432/tcp`, `6379/tcp` без публікації |
| Хто читає реєстр | сервер, classic PAT лише з `read:packages` |
| Хто пише в реєстр | лише job Publish, `GITHUB_TOKEN` прогону з `packages: write` |

## 8. Зрізані кути

Статуси запропонував AI, автор їх погодив: «прийнято» — свідомо лишаємо так, «відкрито» — відомо, виправляється пізніше.

| # | Що | Статус |
|---|---|---|
| 1 | `pre-push` перевіряє робочу теку, а не коміти, що пушаться: гілки C4 і C5 пройшли push разом із чистою C0 | відкрито; CI ловить |
| 2 | `compose.yaml`, `agent.sh` і юніти systemd потрапляють на сервер лише вручну (`scp`) | прийнято, у [delivery.md](spec/delivery.md) «Відомі межі» |
| 3 | Логін GHCR на сервері зберігається у `~/.docker/config.json` без шифрування | прийнято; токен лише на читання |
| 4 | Невдала блокуюча міграція лишає `dirty`; наступна версія не стартує, доки позначку не прибрано вручну | прийнято, процедура в README стейджу |
| 5 | Actions `checkout@v4`, `setup-go@v5`, `setup-node@v4`, `upload-artifact@v4` працюють на Node.js 20, GitHub попереджає про його вилучення | відкрито |
| 6 | Стейдж — одна машина, без бекапів баз | прийнято, «Відомі межі» |
| 7 | Mutation Testing не блокує мердж | прийнято, порога немає |
| 8 | Невдала міграція на стейджі (Z2) не відпрацьована: ні реакція агента на сервері, ні ручне зняття `dirty` | відкрито |

## 9. Що далі

Запропоновано AI, погоджено автором як план.

- Перевіряти в `pre-push` саме коміти, що пушаться (`git stash` або тимчасовий worktree на `<local sha>` з stdin hook-а).
- Оновити actions до версій на Node.js 24.
- Доставляти `compose.yaml` і `agent.sh` тим самим механізмом, що й образи (окремий образ конфігурації), щоб на сервері не лишалось ручних кроків.
