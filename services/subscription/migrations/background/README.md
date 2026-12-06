# Фонові міграції

Застосовуються після перемикання трафіку окремим контейнером: `<сервіс> migrate --background`. Версії — у таблиці `schema_migrations_background`. Правила — [delivery.md](../../../../docs/spec/delivery.md#правила-міграцій), рішення — [ADR-0014](../../../../docs/adr/0014-migrations-split-into-blocking-and-background.md).

- Індекс — лише `CREATE INDEX CONCURRENTLY`, одна інструкція на файл: `CONCURRENTLY` не працює в транзакції. `down` — `DROP INDEX CONCURRENTLY`.
- Оновлення даних — порціями, щоб не тримати блокування на всю таблицю.
- Код не покладається на те, що фонова міграція вже застосована: без індексу запит повільніший, але правильний.
- Перерваний `CREATE INDEX CONCURRENTLY` лишає невалідний індекс і позначку `dirty`; перед повтором індекс прибирають (`DROP INDEX CONCURRENTLY IF EXISTS`) і виправляють версію (`migrate force`).
