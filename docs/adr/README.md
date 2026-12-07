# Записи архітектурних рішень

Формат описано в [standards/adr-format.md](../../standards/adr-format.md).

| № | Рішення | Статус |
|---|---|---|
| [0001](0001-split-into-three-services.md) | Система складається з трьох окремих сервісів | accepted |
| [0002](0002-publish-tag-updates-as-events.md) | Новий тег передається подією, а не gRPC-викликом | accepted |
| [0003](0003-go-workspace-with-a-module-per-service.md) | Go, один репозиторій, окремий модуль на сервіс | accepted |
| [0004](0004-checks-in-one-script-run-by-hooks-and-ci.md) | Перевірки живуть в одному скрипті, який запускають hooks і CI | accepted |
| [0005](0005-postgresql-with-pgx-and-plain-sql.md) | PostgreSQL, драйвер pgx і SQL без ORM | accepted |
| [0006](0006-dependencies-through-wire-and-request-context.md) | Залежності збирає wire, а ID процесу й ініціатор живуть у контексті | accepted |
| [0007](0007-transaction-boundary-through-transactor.md) | Сценарій оголошує межу транзакції через Transactor | accepted |
| [0008](0008-environment-and-integration-tests.md) | Три рівні перевірок: швидкі, інтеграційні й smoke із Docker Compose | accepted |
| [0009](0009-behavior-tests-mutation-and-e2e.md) | Тести перевіряють поведінку; якість міряють покриттям і мутаціями; E2E на Playwright | accepted |
| [0010](0010-host-staging-on-a-hetzner-cloud-vps.md) | Стейдж працює на власному VPS у Hetzner Cloud | approved |
| [0011](0011-staging-pulls-new-images-from-ghcr.md) | Сервер стейджу сам забирає нові образи з GHCR | approved |
| [0012](0012-blue-green-switch-through-traefik-health-checks.md) | Трафік на нову версію перемикає Traefik за перевіркою готовності | approved |
| [0013](0013-migrations-run-from-the-service-image-on-start.md) | Міграції застосовує образ сервісу під час старту | approved |
| [0014](0014-migrations-split-into-blocking-and-background.md) | Міграції поділено на блокуючі структурні й фонові для індексів і даних | approved |
| [0015](0015-commit-messages-checked-in-check-script.md) | Формат повідомлень комітів перевіряє `scripts/check.sh` | approved |
| [0016](0016-web-page-served-by-subscription-from-embedded-static.md) | Веб-сторінку віддає subscription як статику, зібрану з TypeScript і вшиту в бінарник | approved |
| [0017](0017-load-runs-with-k6-against-local-compose.md) | Навантаження відтворює k6 проти локального Docker Compose з фіксованими ресурсами й реальним GitHub | approved |
| [0018](0018-profiler-on-a-separate-internal-port.md) | Профайлер працює на окремому внутрішньому порту й за замовчуванням вимкнений | approved |
| [0019](0019-github-client-extracted-into-a-separate-module.md) | Клієнт GitHub винесено з tracking в окремий модуль `libs/githubclient` | approved |
| [0020](0020-library-declares-the-interfaces-of-its-dependencies.md) | Бібліотека сама оголошує інтерфейси своїх залежностей, а реалізації передає сервіс | approved |
