# Стейдж

Сервер стейджу: Hetzner Cloud, Ubuntu, користувач `deploy`, адреса `https://stage.5-222-53-209.sslip.io` ([ADR-0010](../../docs/adr/0010-host-staging-on-a-hetzner-cloud-vps.md)). Як працює доставка — [delivery.md](../../docs/spec/delivery.md).

| Файл | Що це | Де лежить на сервері |
|---|---|---|
| `cloud-init.yaml` | перше налаштування сервера: Docker, користувач `deploy`, SSH лише за ключем | вставляється під час створення сервера |
| `compose.yaml` | Traefik, три сервіси, PostgreSQL ×2, Redis; назовні лише 80 і 443 | `/srv/reponotifier/compose.yaml` |
| `agent.sh` | один прохід агента деплою: blue-green на новий коміт | `/srv/reponotifier/agent.sh` |
| `reponotifier-deploy.service`, `.timer` | запуск агента раз на хвилину | `/etc/systemd/system/` |
| `.env.example` | змінні й секрети стейджу | `/srv/reponotifier/.env` (справжній, `chmod 600`) |

CI не має доступу до сервера: він лише публікує образи в GHCR, а агент забирає їх сам ([ADR-0011](../../docs/adr/0011-staging-pulls-new-images-from-ghcr.md)). Тому все нижче робиться вручну по SSH, а файли з цієї теки потрапляють на сервер лише тоді, коли їх туди копіюють.

## Встановлення

Один раз, після першого зеленого прогону CI в `main`: тоді в GHCR вже є образи з тегом `:main`.

1. **Токен для читання образів.** Пакети в GHCR приватні. На GitHub створити classic personal access token лише з правом `read:packages`, без строку дії або з довгим строком.
2. **Файли на сервер** (з кореня репозиторію, на своїй машині):

   ```sh
   scp deploy/staging/compose.yaml deploy/staging/agent.sh deploy/staging/.env.example \
       deploy/staging/reponotifier-deploy.service deploy/staging/reponotifier-deploy.timer \
       deploy@5.222.53.209:/srv/reponotifier/
   ```

3. **На сервері** (`ssh deploy@5.222.53.209`):

   ```sh
   cd /srv/reponotifier
   cp .env.example .env && chmod 600 .env && nano .env      # заповнити секрети й ACME_EMAIL
   chmod +x agent.sh
   docker login ghcr.io -u <логін GitHub>                    # пароль — токен із кроку 1
   sudo mv reponotifier-deploy.service reponotifier-deploy.timer /etc/systemd/system/
   sudo systemctl daemon-reload
   sudo systemctl enable --now reponotifier-deploy.timer
   journalctl -u reponotifier-deploy -f                      # перший прохід — протягом хвилини
   ```

4. **Перевірка:**

   ```sh
   curl https://stage.5-222-53-209.sslip.io/version         # {"version":"<SHA останнього коміту в main>"}
   curl https://stage.5-222-53-209.sslip.io/readyz          # {"status":"ready"}
   ```

Якщо `compose.yaml` чи `agent.sh` змінились у репозиторії, крок 2 повторюється для змінених файлів.

## Експлуатація

| Задача | Як |
|---|---|
| Журнал деплоїв | `journalctl -u reponotifier-deploy -f` |
| Що зараз працює | `cat /srv/reponotifier/.deploy.env`; `curl …/version` |
| Відкат | у `.env` задати `PIN_SHA=<sha>`; наступний прохід поверне цей коміт. Прибрати `PIN_SHA`, щоб знову йти за `:main` |
| Деплой не вдався | у журналі — причина й останні рядки логу нового контейнера; стара версія працює. Коміт записано в `.failed`, агент його не повторює, доки в `main` не з'явиться новий коміт або не змінено `PIN_SHA` |
| Фонові міграції не вдались | деплой лишається; виправити й запустити: `docker compose --env-file .env --env-file .deploy.env run --rm <сервіс> migrate --background` |
| Запустити прохід зараз | `sudo systemctl start reponotifier-deploy.service` |

### Міграція впала і лишила `dirty`

Блокуюча міграція виконується однією транзакцією, тож її зміни відкочуються, але `golang-migrate` лишає позначку: `schema_migrations` має `version = N, dirty = true`. Стара версія сервісу далі працює й лишається готовою. Нова версія не стартує, доки позначку не прибрано:

```sh
docker compose --env-file .env --env-file .deploy.env exec postgres-subscription \
  psql -U subscription -d subscription_db -c "UPDATE schema_migrations SET version = <N-1>, dirty = false"
```

Для `tracking` — `postgres-tracker`, користувач `tracker`, база `tracker_db`. Після цього виправлену міграцію приносить новий коміт.

Фоновий `CREATE INDEX CONCURRENTLY` транзакцією не захищений. Якщо він обірвався, спершу прибрати невалідний індекс (`DROP INDEX CONCURRENTLY IF EXISTS <назва>`), потім так само виправити `schema_migrations_background`.

## Перевірка агента без сервера

Агент можна прогнати на локальному Docker з образами з `make images`: у `.env` задати `PULL=0` і `PIN_SHA=<тег локального образу>`. Порти 80 і 443 можна перекрити у `compose.override.yaml` поруч (`ports: !override`).
