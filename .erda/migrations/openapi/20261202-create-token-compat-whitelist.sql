-- One-time compatibility whitelist for access tokens issued before the platform
-- JWT signing key existed. Those tokens carry no kid and cannot be verified by
-- any signing key, so they are accepted, and revoked, through this table only.
-- This migration is the only writer of the table: afterwards it is maintained by
-- the revoke paths (token invalidation, runtime delete, sourcecov addon delete)
-- and nothing fills it again.
--
-- The marker table makes the fill a single execution: the insert only runs while
-- the marker does not exist, so a repeated run (the migration runner records the
-- file, but a manual rerun is possible) inserts nothing at all. A revoked legacy
-- token therefore cannot be whitelisted again.
--
-- The insert only selects tokens without kid, the header of every token signed
-- before this release. Tokens issued afterwards always carry a kid.

CREATE TABLE IF NOT EXISTS `erda_token_compat` (
  `token_hash` char(64) NOT NULL COMMENT 'sha256 of the raw access token',
  `client_id` varchar(64) NOT NULL DEFAULT '' COMMENT 'client the token was issued for',
  `created_at` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (`token_hash`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='access tokens that predate the platform jwt signing key';

CREATE TABLE IF NOT EXISTS `erda_token_compat_marker` (
  `id` tinyint NOT NULL,
  `executed_at` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (`id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='one-time marker of the token compatibility whitelist';

INSERT IGNORE INTO `erda_token_compat` (`token_hash`, `client_id`)
SELECT
  SHA2(`access_key`, 256),
  IFNULL(JSON_UNQUOTE(JSON_EXTRACT(`data`, '$.tokenInfo.ClientID')), '')
FROM `erda_token`
WHERE `type` = 'OAuth2'
  AND `access_key` <> ''
  AND `access_key` LIKE 'eyJhbGciOiJIUzUxMiIsInR5cCI6IkpXVCJ9.%'
  AND NOT EXISTS (SELECT 1 FROM `erda_token_compat_marker`);

INSERT IGNORE INTO `erda_token_compat_marker` (`id`) VALUES (1);
