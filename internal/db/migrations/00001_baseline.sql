-- 基线：与 GORM 模型一一对应的全部表。由 `go run ./cmd/migrate baseline` 从空库生成，
-- 全部是 CREATE TABLE IF NOT EXISTS：已经用 AutoMigrate 建过表的旧库执行它不会有任何改动，
-- 只是在 goose_db_version 里记下版本，之后的增量迁移对两种库一视同仁。
-- 模型变更时不要改这个文件，新增一个迁移；需要重建基线时再整体重新生成。

-- +goose Up

CREATE TABLE IF NOT EXISTS `accounts` (
  `id` bigint unsigned NOT NULL AUTO_INCREMENT,
  `username` varchar(191) DEFAULT NULL,
  `password` longtext,
  `token` longtext,
  `refresh_token` longtext,
  `avatar_url` varchar(512) DEFAULT NULL,
  `bio` varchar(255) DEFAULT NULL,
  `role` varchar(32) DEFAULT 'user',
  PRIMARY KEY (`id`),
  UNIQUE KEY `uni_accounts_username` (`username`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS `chat_conversations` (
  `id` bigint unsigned NOT NULL AUTO_INCREMENT,
  `account_id` bigint unsigned NOT NULL,
  `title` varchar(200) NOT NULL DEFAULT '',
  `status` varchar(16) NOT NULL DEFAULT 'active',
  `last_message_at` datetime(3) DEFAULT NULL,
  `created_at` datetime(3) DEFAULT NULL,
  `updated_at` datetime(3) DEFAULT NULL,
  `deleted_at` datetime(3) DEFAULT NULL,
  PRIMARY KEY (`id`),
  KEY `idx_conv_account` (`account_id`),
  KEY `idx_conv_status` (`status`),
  KEY `idx_chat_conversations_last_message_at` (`last_message_at`),
  KEY `idx_chat_conversations_deleted_at` (`deleted_at`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS `chat_messages` (
  `id` bigint unsigned NOT NULL AUTO_INCREMENT,
  `conversation_id` bigint unsigned NOT NULL,
  `role` varchar(16) NOT NULL,
  `content` text NOT NULL,
  `intent` varchar(32) NOT NULL DEFAULT '',
  `metadata` text,
  `created_at` datetime(3) DEFAULT NULL,
  `deleted_at` datetime(3) DEFAULT NULL,
  PRIMARY KEY (`id`),
  KEY `idx_msg_conv` (`conversation_id`),
  KEY `idx_msg_role` (`role`),
  KEY `idx_chat_messages_created_at` (`created_at`),
  KEY `idx_chat_messages_deleted_at` (`deleted_at`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS `comments` (
  `id` bigint unsigned NOT NULL AUTO_INCREMENT,
  `account_id` bigint unsigned DEFAULT NULL,
  `video_id` bigint unsigned DEFAULT NULL,
  `content` text,
  `reply_to` bigint unsigned DEFAULT NULL,
  `mentioned` varchar(512) DEFAULT NULL,
  `created_at` datetime(3) DEFAULT NULL,
  PRIMARY KEY (`id`),
  KEY `idx_comment_account` (`account_id`),
  KEY `idx_comment_video` (`video_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS `follows` (
  `id` bigint unsigned NOT NULL AUTO_INCREMENT,
  `account_id` bigint unsigned DEFAULT NULL,
  `target_id` bigint unsigned DEFAULT NULL,
  `created_at` datetime(3) DEFAULT NULL,
  PRIMARY KEY (`id`),
  UNIQUE KEY `idx_follow_user_target` (`account_id`,`target_id`),
  KEY `idx_follow_account` (`account_id`),
  KEY `idx_follow_target` (`target_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS `games` (
  `id` bigint unsigned NOT NULL AUTO_INCREMENT,
  `author_id` bigint unsigned DEFAULT NULL,
  `username` varchar(255) DEFAULT NULL,
  `title` varchar(255) DEFAULT NULL,
  `description` text,
  `icon_path` varchar(512) DEFAULT NULL,
  `icon_url` varchar(512) DEFAULT NULL,
  `play_path` varchar(512) DEFAULT NULL,
  `play_url` varchar(512) DEFAULT NULL,
  `play_count` bigint DEFAULT NULL,
  `created_at` datetime(3) DEFAULT NULL,
  `updated_at` datetime(3) DEFAULT NULL,
  PRIMARY KEY (`id`),
  KEY `idx_game_author` (`author_id`),
  KEY `idx_game_created_at` (`created_at`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS `hot_searches` (
  `id` bigint unsigned NOT NULL AUTO_INCREMENT,
  `keyword` varchar(191) NOT NULL,
  `count` bigint DEFAULT NULL,
  `updated_at` datetime(3) DEFAULT NULL,
  PRIMARY KEY (`id`),
  UNIQUE KEY `uni_hot_searches_keyword` (`keyword`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS `interest_profiles` (
  `account_id` bigint unsigned NOT NULL,
  `long_term_json` text,
  `embedding_json` mediumtext,
  `source_event_id` varchar(64) DEFAULT NULL,
  `provider` varchar(32) DEFAULT NULL,
  `model` varchar(64) DEFAULT NULL,
  `prompt_version` varchar(32) DEFAULT NULL,
  `generated_at` datetime(3) DEFAULT NULL,
  `updated_at` datetime(3) DEFAULT NULL,
  PRIMARY KEY (`account_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS `likes` (
  `id` bigint unsigned NOT NULL AUTO_INCREMENT,
  `account_id` bigint unsigned DEFAULT NULL,
  `video_id` bigint unsigned DEFAULT NULL,
  `created_at` datetime(3) DEFAULT NULL,
  PRIMARY KEY (`id`),
  UNIQUE KEY `idx_like_user_video` (`account_id`,`video_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS `messages` (
  `id` bigint unsigned NOT NULL AUTO_INCREMENT,
  `from_id` bigint unsigned DEFAULT NULL,
  `to_id` bigint unsigned DEFAULT NULL,
  `type` varchar(32) DEFAULT 'text',
  `content` text,
  `video_id` bigint unsigned DEFAULT NULL,
  `comment_id` bigint unsigned DEFAULT NULL,
  `title` varchar(255) DEFAULT NULL,
  `cover_url` varchar(512) DEFAULT NULL,
  `is_read` tinyint(1) DEFAULT NULL,
  `created_at` datetime(3) DEFAULT NULL,
  PRIMARY KEY (`id`),
  KEY `idx_message_sender` (`from_id`),
  KEY `idx_message_receiver` (`to_id`),
  KEY `idx_message_type` (`type`),
  KEY `idx_message_video` (`video_id`),
  KEY `idx_message_comment` (`comment_id`),
  KEY `idx_message_is_read` (`is_read`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS `moderation_records` (
  `id` bigint unsigned NOT NULL AUTO_INCREMENT,
  `target_type` varchar(16) DEFAULT NULL,
  `target_id` bigint unsigned DEFAULT NULL,
  `content` text,
  `risk_score` bigint DEFAULT NULL,
  `risk_level` varchar(16) DEFAULT NULL,
  `hit_words` text,
  `action` varchar(16) DEFAULT NULL,
  `created_at` datetime(3) DEFAULT NULL,
  PRIMARY KEY (`id`),
  KEY `idx_record_target` (`target_type`,`target_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS `order_items` (
  `id` bigint unsigned NOT NULL AUTO_INCREMENT,
  `order_id` bigint unsigned DEFAULT NULL,
  `product_id` bigint unsigned DEFAULT NULL,
  `title` varchar(255) DEFAULT NULL,
  `price` bigint DEFAULT NULL,
  `quantity` bigint DEFAULT NULL,
  `created_at` datetime(3) DEFAULT NULL,
  PRIMARY KEY (`id`),
  KEY `idx_order_item_order` (`order_id`),
  KEY `idx_order_item_product` (`product_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS `orders` (
  `id` bigint unsigned NOT NULL AUTO_INCREMENT,
  `order_no` varchar(64) DEFAULT NULL,
  `idempotency_key` varchar(64) DEFAULT NULL,
  `buyer_id` bigint unsigned DEFAULT NULL,
  `seller_id` bigint unsigned DEFAULT NULL,
  `status` varchar(32) DEFAULT 'pending_payment',
  `total_amount` bigint DEFAULT NULL,
  `created_at` datetime(3) DEFAULT NULL,
  `updated_at` datetime(3) DEFAULT NULL,
  PRIMARY KEY (`id`),
  UNIQUE KEY `idx_order_no` (`order_no`),
  UNIQUE KEY `idx_order_idem` (`idempotency_key`),
  KEY `idx_order_buyer` (`buyer_id`),
  KEY `idx_order_seller` (`seller_id`),
  KEY `idx_order_status` (`status`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS `products` (
  `id` bigint unsigned NOT NULL AUTO_INCREMENT,
  `seller_id` bigint unsigned DEFAULT NULL,
  `title` varchar(255) DEFAULT NULL,
  `description` text,
  `price` bigint DEFAULT NULL,
  `stock` bigint DEFAULT NULL,
  `status` varchar(32) DEFAULT 'on_sale',
  `version` bigint DEFAULT '0',
  `created_at` datetime(3) DEFAULT NULL,
  `updated_at` datetime(3) DEFAULT NULL,
  PRIMARY KEY (`id`),
  KEY `idx_product_seller` (`seller_id`),
  KEY `idx_product_price` (`price`),
  KEY `idx_product_status` (`status`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS `profile_behavior_events` (
  `event_id` varchar(64) NOT NULL,
  `account_id` bigint unsigned DEFAULT NULL,
  `video_id` bigint unsigned DEFAULT NULL,
  `action` varchar(16) DEFAULT NULL,
  `duration_ms` bigint DEFAULT NULL,
  `created_at` datetime(3) DEFAULT NULL,
  `experiment_variant` varchar(32) DEFAULT NULL,
  PRIMARY KEY (`event_id`),
  KEY `idx_profile_event_account` (`account_id`),
  KEY `idx_profile_event_video` (`video_id`),
  KEY `idx_profile_event_action` (`action`),
  KEY `idx_profile_event_created` (`created_at`),
  KEY `idx_profile_event_variant` (`experiment_variant`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS `reports` (
  `id` bigint unsigned NOT NULL AUTO_INCREMENT,
  `reporter_id` bigint unsigned DEFAULT NULL,
  `target_type` varchar(16) DEFAULT NULL,
  `target_id` bigint unsigned DEFAULT NULL,
  `reason` varchar(512) DEFAULT NULL,
  `status` varchar(16) DEFAULT NULL,
  `source` varchar(16) DEFAULT NULL,
  `result` text,
  `handler_id` bigint unsigned DEFAULT NULL,
  `created_at` datetime(3) DEFAULT NULL,
  `updated_at` datetime(3) DEFAULT NULL,
  PRIMARY KEY (`id`),
  KEY `idx_report_reporter` (`reporter_id`),
  KEY `idx_report_target` (`target_type`,`target_id`),
  KEY `idx_report_status` (`status`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS `search_histories` (
  `id` bigint unsigned NOT NULL AUTO_INCREMENT,
  `account_id` bigint unsigned DEFAULT NULL,
  `keyword` varchar(255) DEFAULT NULL,
  `created_at` datetime(3) DEFAULT NULL,
  PRIMARY KEY (`id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS `video_ai_meta` (
  `video_id` bigint unsigned NOT NULL,
  `tags` varchar(512) DEFAULT NULL,
  `summary` text,
  `quality_score` bigint DEFAULT NULL,
  `quality_reason` varchar(255) DEFAULT NULL,
  `frames` varchar(512) DEFAULT NULL,
  `status` varchar(16) DEFAULT NULL,
  `provider` varchar(32) DEFAULT NULL,
  `model` varchar(64) DEFAULT NULL,
  `prompt_version` varchar(32) DEFAULT NULL,
  `error_message` varchar(512) DEFAULT NULL,
  `embedding` text,
  `embed_model` varchar(64) DEFAULT NULL,
  `embed_dim` bigint DEFAULT NULL,
  `analyzed_at` datetime(3) DEFAULT NULL,
  `created_at` datetime(3) DEFAULT NULL,
  `updated_at` datetime(3) DEFAULT NULL,
  PRIMARY KEY (`video_id`),
  KEY `idx_ai_meta_status` (`status`),
  KEY `idx_ai_meta_embed_model` (`embed_model`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS `videos` (
  `id` bigint unsigned NOT NULL AUTO_INCREMENT,
  `author_id` bigint unsigned DEFAULT NULL,
  `username` varchar(255) DEFAULT NULL,
  `title` varchar(255) DEFAULT NULL,
  `video_path` varchar(512) DEFAULT NULL,
  `cover_path` varchar(512) DEFAULT NULL,
  `play_url` varchar(512) DEFAULT NULL,
  `cover_url` varchar(512) DEFAULT NULL,
  `duration` bigint DEFAULT NULL,
  `description` text,
  `tags` varchar(512) DEFAULT NULL,
  `view_count` bigint DEFAULT NULL,
  `like_count` bigint DEFAULT NULL,
  `comment_count` bigint DEFAULT NULL,
  `horizontal` varchar(16) DEFAULT NULL,
  `hls_url` varchar(512) DEFAULT NULL,
  `dash_url` varchar(512) DEFAULT NULL,
  `process_state` varchar(16) DEFAULT NULL,
  `content_tags` varchar(512) DEFAULT NULL,
  `visibility` varchar(16) NOT NULL DEFAULT 'public',
  `created_at` datetime(3) DEFAULT NULL,
  `updated_at` datetime(3) DEFAULT NULL,
  PRIMARY KEY (`id`),
  KEY `idx_video_author` (`author_id`),
  KEY `idx_video_process_state` (`process_state`),
  KEY `idx_video_visibility` (`visibility`),
  KEY `idx_video_created_at` (`created_at`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

-- +goose Down

DROP TABLE IF EXISTS `videos`;
DROP TABLE IF EXISTS `video_ai_meta`;
DROP TABLE IF EXISTS `search_histories`;
DROP TABLE IF EXISTS `reports`;
DROP TABLE IF EXISTS `profile_behavior_events`;
DROP TABLE IF EXISTS `products`;
DROP TABLE IF EXISTS `orders`;
DROP TABLE IF EXISTS `order_items`;
DROP TABLE IF EXISTS `moderation_records`;
DROP TABLE IF EXISTS `messages`;
DROP TABLE IF EXISTS `likes`;
DROP TABLE IF EXISTS `interest_profiles`;
DROP TABLE IF EXISTS `hot_searches`;
DROP TABLE IF EXISTS `games`;
DROP TABLE IF EXISTS `follows`;
DROP TABLE IF EXISTS `comments`;
DROP TABLE IF EXISTS `chat_messages`;
DROP TABLE IF EXISTS `chat_conversations`;
DROP TABLE IF EXISTS `accounts`;
