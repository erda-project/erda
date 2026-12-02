-- Archive non-expiring service tokens older than 180 days.
-- This migration only archives, it never deletes.
-- Deletion is a manual operation performed after the archive has been
-- reviewed, so repeated `admin update` runs can never remove live tokens.
--
-- Idempotency: the table is created with IF NOT EXISTS and the insert uses
-- INSERT IGNORE with a (id, batch) primary key, so running this file twice
-- only re-inserts the same rows as no-ops.
--
-- Runtime file tokens are issued for the orchestrator client, which is not in
-- the client list below, so they are never archived.

CREATE TABLE IF NOT EXISTS `erda_token_archive` (
  `id` varchar(36) NOT NULL COMMENT 'token id, erda_token.id',
  `org_id` bigint(20) NOT NULL DEFAULT 0 COMMENT 'org id',
  `org_name` varchar(50) NOT NULL DEFAULT '' COMMENT 'org name',
  `secret_key` char(32) NOT NULL DEFAULT '' COMMENT 'token secret key',
  `code` varchar(191) NOT NULL DEFAULT '' COMMENT 'oauth2 code',
  `access_key` varchar(4096) NOT NULL DEFAULT '' COMMENT 'access token',
  `status` varchar(4096) NOT NULL DEFAULT '' COMMENT 'token status',
  `description` varchar(255) NOT NULL DEFAULT '' COMMENT 'token description',
  `data` text NOT NULL COMMENT 'token data',
  `scope` varchar(24) NOT NULL DEFAULT '' COMMENT 'token scope',
  `scope_id` varchar(128) NOT NULL DEFAULT '' COMMENT 'token scope id',
  `type` varchar(24) NOT NULL DEFAULT '' COMMENT 'token type',
  `creator_id` varchar(255) NOT NULL DEFAULT '' COMMENT 'creator user id',
  `token_created_at` datetime NOT NULL DEFAULT '1970-01-01 00:00:00' COMMENT 'created time of the archived token',
  `created_at` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP COMMENT 'created time',
  `updated_at` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP COMMENT 'updated time',
  `refresh` varchar(4096) NOT NULL DEFAULT '' COMMENT 'refresh token',
  `soft_deleted_at` bigint NOT NULL DEFAULT '0' COMMENT 'soft deleted time',
  `batch` varchar(64) NOT NULL DEFAULT '' COMMENT 'archive batch',
  PRIMARY KEY (`id`, `batch`),
  KEY `idx_batch` (`batch`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='archived erda tokens';

INSERT IGNORE INTO `erda_token_archive` (`id`, `org_id`, `org_name`, `secret_key`, `code`, `access_key`,
  `status`, `description`, `data`, `scope`, `scope_id`, `type`, `creator_id`, `token_created_at`,
  `refresh`, `soft_deleted_at`, `batch`)
SELECT
  `id`, 0, '', `secret_key`, `code`, `access_key`, `status`, `description`, `data`,
  `scope`, `scope_id`, `type`, `creator_id`, `created_at`,
  `refresh`, `soft_deleted_at`, 'batch-180d'
FROM `erda_token`
WHERE `type` = 'OAuth2'
  AND `expired_at` IS NULL
  AND `created_at` < DATE_SUB(NOW(), INTERVAL 180 DAY)
  AND JSON_UNQUOTE(JSON_EXTRACT(`data`, '$.tokenInfo.ClientID')) IN ('pipeline', 'fdp', 'action-runner', 'elf');
