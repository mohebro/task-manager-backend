-- Migration DOWN: 002_create_tasks
-- Drops the tasks table (and its indexes), restoring the exact
-- schema that existed before this migration.

DROP TABLE IF EXISTS tasks;
