-- The seed of tracker_db for the load environment (docs/spec/performance.md, "Дані"); never in production. The same
-- 2 000 repositories as in subscription_db, already known, so scenario L2 measures the path without GitHub and only
-- scenario L3, with the real repositories of load/data/repos.txt, reaches it.
CREATE EXTENSION IF NOT EXISTS pg_stat_statements;

INSERT INTO repositories (id, full_name, last_seen_tag)
SELECT i, 'load-owner-' || i || '/repo-' || i, 'v1.0.0'
FROM generate_series(1, 2000) AS i;

SELECT setval(pg_get_serial_sequence('repositories', 'id'), 2000);
