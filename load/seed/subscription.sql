-- The seed of subscription_db for the load environment (docs/spec/performance.md, "Дані"): the state of a system that
-- has worked for a long time. Applied by scripts/check.sh after the blocking migrations and before the background ones;
-- never in production. Deterministic: every email, repository and token follows from the row number, so the load
-- generator (load/k6/load.ts) computes them by the same formula without reading the database. Every address is in the
-- reserved .test domain (RFC 2606), which no mail server accepts.
CREATE EXTENSION IF NOT EXISTS pg_stat_statements;

-- 100 000 users: user<i>@load.test.
INSERT INTO users (id, email, created_at)
SELECT i, 'user' || i || '@load.test', now() - interval '400 days' + i * interval '5 minutes'
FROM generate_series(1, 100000) AS i;

-- 2 000 repositories, the same names and tag as in tracker_db, so a subscription to them never reaches GitHub.
INSERT INTO repositories (id, full_name, last_seen_tag)
SELECT i, 'load-owner-' || i || '/repo-' || i, 'v1.0.0'
FROM generate_series(1, 2000) AS i;

-- 500 000 subscriptions, five per user: subscription s belongs to user (s - 1) / 5 + 1 and to repository
-- (s - 1) % 2000 + 1, five different repositories per user. Every fifth (s % 5 = 0) is unconfirmed: scenario L4
-- confirms them, scenario L5 unsubscribes the others. The token is md5('sub-' || s) written as a UUID.
INSERT INTO subscriptions (id, user_id, repository_id, token, is_confirmed, created_at)
SELECT s,
       (s - 1) / 5 + 1,
       (s - 1) % 2000 + 1,
       md5('sub-' || s)::uuid::text,
       s % 5 <> 0,
       now() - interval '365 days' + s * interval '1 minute'
FROM generate_series(1, 500000) AS s;

-- A saga for every unconfirmed subscription, waiting for the confirmation email.
INSERT INTO subscription_sagas (subscription_id)
SELECT s
FROM generate_series(5, 500000, 5) AS s;

-- 1 000 000 pending commands: no relay publishes the outbox yet, so it only grows. Each is the confirmation command of
-- an unconfirmed subscription, the typical record of the table.
INSERT INTO outbox_messages (queue, payload, created_at)
SELECT 'confirmations',
       jsonb_build_object(
           'email', 'user' || (s - 1) / 5 + 1 || '@load.test',
           'repo_name', 'load-owner-' || (s - 1) % 2000 + 1 || '/repo-' || (s - 1) % 2000 + 1,
           'token', md5('sub-' || s)::uuid::text,
           'saga_id', s / 5,
           'subscription_id', s,
           'request_id', md5('req-' || i)::uuid::text
       ),
       now() - interval '365 days' + i * interval '30 seconds'
FROM generate_series(1, 1000000) AS i,
     LATERAL (SELECT ((i - 1) % 100000 + 1) * 5 AS s) AS sub;

SELECT setval(pg_get_serial_sequence('users', 'id'), 100000);
SELECT setval(pg_get_serial_sequence('repositories', 'id'), 2000);
SELECT setval(pg_get_serial_sequence('subscriptions', 'id'), 500000);
SELECT setval(pg_get_serial_sequence('subscription_sagas', 'id'), (SELECT max(id) FROM subscription_sagas));
SELECT setval(pg_get_serial_sequence('outbox_messages', 'id'), (SELECT max(id) FROM outbox_messages));
