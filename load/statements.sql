-- The ten most expensive statements of the steady phase (docs/spec/performance.md, "База"); make profile resets
-- pg_stat_statements when the warm-up ends and runs this after the load.
\pset pager off

SELECT calls,
       round(total_exec_time::numeric, 1) AS total_ms,
       round(mean_exec_time::numeric, 3) AS mean_ms,
       round(max_exec_time::numeric, 3) AS max_ms,
       rows,
       shared_blks_hit,
       shared_blks_read,
       left(regexp_replace(query, '\s+', ' ', 'g'), 240) AS query
FROM pg_stat_statements
WHERE dbid = (SELECT oid FROM pg_database WHERE datname = current_database())
ORDER BY total_exec_time DESC
LIMIT 10;
