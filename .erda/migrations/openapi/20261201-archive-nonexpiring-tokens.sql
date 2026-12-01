-- Archive non-expiring service tokens older than 180 days.
-- This migration only archives, it never deletes.
-- Deletion is a manual operation performed after the archive has been
-- reviewed, so repeated `admin update` runs can never remove live tokens.
--
-- Idempotency: the table is created with IF NOT EXISTS and the insert uses
-- INSERT IGNORE with a (id, batch) primary key, so running this file twice
-- only re-inserts the same rows as no-ops.

CREATE TABLE IF NOT EXISTS `erda_token_archive` (
  `id` varchar(36) NOT NULL,
  `secret_key` char(32) NOT NULL DEFAULT '',
  `code` varchar(191) NOT NULL DEFAULT '',
  `access_key` varchar(4096) NOT NULL DEFAULT '',
  `status` varchar(4096) NOT NULL DEFAULT '',
  `description` varchar(255) NOT NULL DEFAULT '',
  `data` text NOT NULL,
  `scope` varchar(24) NOT NULL DEFAULT '',
  `scope_id` varchar(128) NOT NULL DEFAULT '',
  `type` varchar(24) NOT NULL DEFAULT '',
  `creator_id` varchar(255) NOT NULL DEFAULT '',
  `created_at` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP,
  `updated_at` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  `expired_at` datetime DEFAULT NULL,
  `refresh` varchar(4096) NOT NULL DEFAULT '',
  `soft_deleted_at` bigint NOT NULL DEFAULT '0',
  `batch` varchar(64) NOT NULL DEFAULT '',
  PRIMARY KEY (`id`, `batch`),
  KEY `idx_batch` (`batch`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='archived erda tokens';

INSERT IGNORE INTO `erda_token_archive`
SELECT
  `id`, `secret_key`, `code`, `access_key`, `status`, `description`, `data`,
  `scope`, `scope_id`, `type`, `creator_id`, `created_at`, `updated_at`,
  `expired_at`, `refresh`, `soft_deleted_at`, 'batch-180d'
FROM `erda_token`
WHERE `type` = 'OAuth2'
  AND `expired_at` IS NULL
  AND `created_at` < DATE_SUB(NOW(), INTERVAL 180 DAY)
  AND JSON_UNQUOTE(JSON_EXTRACT(`data`, '$.tokenInfo.ClientID')) IN ('pipeline', 'fdp', 'action-runner', 'elf')
  AND (
    `access_key` = ''
    OR `access_key` NOT IN (
      SELECT `file_token` FROM `ps_v2_project_runtimes`
      WHERE `file_token` <> '' AND `file_token` IS NOT NULL
    )
  );
