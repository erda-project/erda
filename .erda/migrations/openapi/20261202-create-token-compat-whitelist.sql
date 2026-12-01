-- Compatibility whitelist for access tokens issued before the platform JWT
-- signing key existed. Those tokens carry no kid and cannot be verified by any
-- signing key, so they are accepted, and revocable, through this table only.
--
-- erda-server runs the same backfill on every start, which covers tokens that
-- were issued between this migration and the restart of the components.
--
-- Idempotency: the table is created with IF NOT EXISTS and the insert ignores
-- existing rows, so running this file twice changes nothing.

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
