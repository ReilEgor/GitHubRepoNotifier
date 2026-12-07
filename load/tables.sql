-- The volume of every table and how its rows are read (docs/spec/performance.md, "База"). make profile runs it before
-- and after the load: the difference shows what the load wrote and which scans it caused.
\pset pager off

\echo '== tables: live and dead rows, sequential and index scans, size with indexes'
SELECT relname AS table_name,
       n_live_tup AS live_rows,
       n_dead_tup AS dead_rows,
       seq_scan,
       seq_tup_read,
       idx_scan,
       pg_size_pretty(pg_total_relation_size(relid)) AS total_size
FROM pg_stat_user_tables
ORDER BY relname;

\echo '== indexes: scans and size'
SELECT relname AS table_name,
       indexrelname AS index_name,
       idx_scan,
       idx_tup_read,
       pg_size_pretty(pg_relation_size(indexrelid)) AS size
FROM pg_stat_user_indexes
ORDER BY relname, indexrelname;
