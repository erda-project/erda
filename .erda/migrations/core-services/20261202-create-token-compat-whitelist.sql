-- One-time compatibility whitelist for access tokens issued before the platform
-- JWT signing key existed. Those tokens carry no kid and cannot be verified by
-- any signing key, so they are accepted, and revoked, through this table only.
-- This migration is the only writer of the table: afterwards it is maintained by
-- the revoke paths (token invalidation, runtime delete, sourcecov addon delete)
-- and nothing fills it again.
--
-- The migration runner records the file in schema_migration_history, so the
-- fill runs once. A manual rerun is harmless as well: the insert only selects
-- tokens without kid, the header of every token signed before this release, so
-- a newly issued token can never be selected, INSERT IGNORE leaves existing
-- rows untouched, and revoking a legacy token also deletes its erda_token row,
-- leaving nothing for a rerun to whitelist again.

CREATE TABLE IF NOT EXISTS `erda_token_compat` (
  `token_hash` char(64) NOT NULL COMMENT 'sha256 of the raw access token',
  `client_id` varchar(64) NOT NULL DEFAULT '' COMMENT 'client the token was issued for',
  `created_at` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (`token_hash`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='access tokens that predate the platform jwt signing key';

INSERT IGNORE INTO `erda_token_compat` (`token_hash`, `client_id`)
SELECT
  SHA2(`access_key`, 256),
  IFNULL(JSON_UNQUOTE(JSON_EXTRACT(`data`, '$.tokenInfo.ClientID')), '')
FROM `erda_token`
WHERE `type` = 'OAuth2'
  AND `access_key` <> ''
  AND `access_key` LIKE 'eyJhbGciOiJIUzUxMiIsInR5cCI6IkpXVCJ9.%';
