-- The plan of every query of the API scenarios (docs/spec/queries.md, "Сценарії API") on the seeded subscription_db.
-- make profile runs it after the load. The queries are prepared, as pgx sends them, and executed with values of the
-- seed; every statement that writes runs in a transaction that is rolled back, so the data stays as the load left it.
\pset pager off

PREPARE repository_get_or_create(text, text) AS
INSERT INTO repositories (full_name, last_seen_tag) VALUES ($1, NULLIF($2, ''))
ON CONFLICT (full_name) DO UPDATE SET full_name = EXCLUDED.full_name
RETURNING id, full_name;

PREPARE user_get_or_create(text) AS
INSERT INTO users (email) VALUES ($1)
ON CONFLICT (email) DO UPDATE SET email = EXCLUDED.email
RETURNING id, email, created_at;

PREPARE subscription_upsert(bigint, bigint, text) AS
INSERT INTO subscriptions (user_id, repository_id, token, is_confirmed) VALUES ($1, $2, $3, FALSE)
ON CONFLICT (user_id, repository_id) DO UPDATE
SET token = CASE WHEN subscriptions.is_confirmed THEN subscriptions.token ELSE EXCLUDED.token END
RETURNING id, token, is_confirmed, created_at;

PREPARE saga_create(bigint) AS
INSERT INTO subscription_sagas (subscription_id, status, current_step) VALUES ($1, 'STARTED', 'SEND_CONFIRMATION')
RETURNING id;

PREPARE outbox_insert(text, jsonb) AS
INSERT INTO outbox_messages (queue, payload) VALUES ($1, $2);

PREPARE subscription_get_by_token(text) AS
SELECT s.id, s.user_id, u.email, s.repository_id, r.full_name, s.token, s.is_confirmed, s.created_at
FROM subscriptions s
JOIN users u ON u.id = s.user_id
JOIN repositories r ON r.id = s.repository_id
WHERE s.token = $1;

PREPARE subscription_confirm(bigint) AS
UPDATE subscriptions SET is_confirmed = TRUE WHERE id = $1;

PREPARE subscription_list_by_email(text) AS
SELECT s.id, u.email, r.full_name, s.is_confirmed, r.last_seen_tag, s.created_at
FROM subscriptions s
JOIN users u ON u.id = s.user_id
JOIN repositories r ON r.id = s.repository_id
WHERE u.email = $1
ORDER BY s.created_at DESC, s.id DESC;

PREPARE subscription_delete(bigint) AS
DELETE FROM subscriptions WHERE id = $1;

\echo '== RepositoryRepository.GetOrCreate: a known repository (SC-1)'
BEGIN;
EXPLAIN (ANALYZE, BUFFERS) EXECUTE repository_get_or_create('load-owner-7/repo-7', 'v1.0.0');
ROLLBACK;

\echo '== UserRepository.GetOrCreate: a known user (SC-1)'
BEGIN;
EXPLAIN (ANALYZE, BUFFERS) EXECUTE user_get_or_create('user4242@load.test');
ROLLBACK;

\echo '== UserRepository.GetOrCreate: a new user (SC-1)'
BEGIN;
EXPLAIN (ANALYZE, BUFFERS) EXECUTE user_get_or_create('explain-new@load.test');
ROLLBACK;

\echo '== SubscriptionRepository.Upsert: a new pair (SC-1)'
BEGIN;
EXPLAIN (ANALYZE, BUFFERS) EXECUTE subscription_upsert(4242, 1999, 'aaaaaaaa-0000-4000-8000-000000000001');
ROLLBACK;

\echo '== SubscriptionRepository.Upsert: an unconfirmed pair gets a new token (SC-1)'
BEGIN;
EXPLAIN (ANALYZE, BUFFERS) EXECUTE subscription_upsert(4242, 1210, 'aaaaaaaa-0000-4000-8000-000000000002');
ROLLBACK;

\echo '== SagaRepository.Create (SC-1)'
BEGIN;
EXPLAIN (ANALYZE, BUFFERS) EXECUTE saga_create(21210);
ROLLBACK;

\echo '== OutboxRepository.Insert (SC-1, SC-3, SC-6)'
BEGIN;
EXPLAIN (ANALYZE, BUFFERS) EXECUTE outbox_insert('confirmations',
    '{"email": "user4242@load.test", "repo_name": "load-owner-1210/repo-1210", "token": "t", "saga_id": 1, "subscription_id": 21210}');
ROLLBACK;

\echo '== SubscriptionRepository.GetByToken (SC-3, SC-6)'
EXPLAIN (ANALYZE, BUFFERS) EXECUTE subscription_get_by_token(md5('sub-21210')::uuid::text);

\echo '== SubscriptionRepository.Confirm (SC-3)'
BEGIN;
EXPLAIN (ANALYZE, BUFFERS) EXECUTE subscription_confirm(21210);
ROLLBACK;

\echo '== SubscriptionRepository.ListByEmail (SC-5)'
EXPLAIN (ANALYZE, BUFFERS) EXECUTE subscription_list_by_email('user4242@load.test');

\echo '== SubscriptionRepository.Delete (SC-6, SC-2)'
BEGIN;
EXPLAIN (ANALYZE, BUFFERS) EXECUTE subscription_delete(21209);
ROLLBACK;
