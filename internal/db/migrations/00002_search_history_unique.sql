-- 搜索历史按 (account_id, keyword) 只保留一条：同一个词再次搜索时刷新时间，而不是再插一行。
-- 旧库里可能已经有重复行，先按最新的 created_at 去重，再建唯一索引。
-- 索引是否已存在两种情况都要能过：用 AutoMigrate 新建过的库已经带着这个索引。

-- +goose Up

-- 保留每组里 id 最大的那条（id 最大的也最接近“最近搜索”），其余删除
DELETE h FROM `search_histories` h
JOIN `search_histories` newer
  ON newer.`account_id` = h.`account_id`
 AND newer.`keyword` = h.`keyword`
 AND newer.`id` > h.`id`;

-- MySQL 的 CREATE INDEX 没有 IF NOT EXISTS，用 information_schema 判断后再执行。
-- 用户变量在同一个迁移里有效：goose 在同一个连接上顺序执行这些语句。
SET @has_idx := (
  SELECT COUNT(1) FROM information_schema.STATISTICS
  WHERE TABLE_SCHEMA = DATABASE()
    AND TABLE_NAME = 'search_histories'
    AND INDEX_NAME = 'uk_search_history_account_keyword'
);
SET @ddl := IF(@has_idx = 0,
  'CREATE UNIQUE INDEX `uk_search_history_account_keyword` ON `search_histories` (`account_id`, `keyword`)',
  'SELECT 1');
PREPARE ddl_stmt FROM @ddl;
EXECUTE ddl_stmt;
DEALLOCATE PREPARE ddl_stmt;

-- +goose Down

DROP INDEX `uk_search_history_account_keyword` ON `search_histories`;
