# JWT Access Token Lifecycle

How `erda-server` signs OAuth2 access tokens, how tokens issued before the
platform signing key keep working, and what revokes them.

## Signing key

`erda-server` signs every OAuth2 access token with a key injected by the installer:

| Variable | Meaning |
|---|---|
| `OAUTH2_JWT_SIGNING_KEY` | Current signing key, base64 encoded, at least 32 bytes. Required: `erda-server` refuses to start without it. |
| `OAUTH2_JWT_SIGNING_KEY_PREVIOUS` | Previous key, accepted for verification during a rotation window. |
| `OAUTH2_JWT_PREVIOUS_KEY_EXPIRES_AT` | RFC3339 deadline of the previous key. Empty means "until the next rotation". |

New tokens carry a `kid` header with the fingerprint of the signing key, so a token
is verified with the key it was signed with. Tokens signed with the previous key
stop working once the grace window ends.

Rotate with:

```text
admin rotate-jwt-key --grace 1h
```

The command reuses the key stored in the Dice CR, generates a new one, backs the
previous key up on the installer host, and waits for the components to roll out.

## Legacy tokens

Before this release the signing key was a hardcoded constant in the source code.
Those tokens carry **no** `kid` header and cannot be verified by any key the
platform holds. They are accepted only while their sha256 is present in the
compatibility whitelist:

```text
erda_token_compat(id, token_hash, client_id, created_at)
```

`token_hash` is unique, that is the column every lookup uses; `id` follows the
platform table convention.

The whitelist has no expiry: runtime file tokens and sourcecov addon tokens are
long lived by design, so they stay usable until they are explicitly revoked.

The table is filled exactly once, by
`.erda/migrations/core-services/20261202-create-token-compat-whitelist.sql`
during `admin update`, before the components restart. The script sits in
`core-services` because it reads `erda_token`, and the migration runner only
allows a script to reference tables declared in its own module. The runner
records the file in `schema_migration_history`, so the fill runs once and no
component fills the table at runtime.

The script ships inside the migration bundle (the `erda-migration-legacy` image
plus the `sqls/erda` directory); replacing only one of the two leaves the
upgrade without the script or without the runner.

Only tokens without a `kid` are selected. That header only exists on tokens
signed before the platform key was introduced, so running the statement again
can never whitelist a newly issued token, and `INSERT IGNORE` leaves existing
rows untouched. Revoking a legacy token also deletes its `erda_token` row, so a
manual rerun has nothing to whitelist again either.

Tokens issued while the release is rolling out (after the migration, before the
old `erda-server` is replaced) are not whitelisted. A runtime picks a fresh token
on its next deployment, which is also when its file list is checked, so the
impact is limited to a deployment that runs inside that window.

The same whitelist replaces the former `FILE_TOKEN_LEGACY_COMPAT` switch: a
runtime file token without a file scope is only accepted while it is listed,
otherwise the download fails with 403 and asks for a redeploy.

## Revocation

Revoking a token means deleting its `erda_token` row, which the gateway checks on
every request, and its whitelist row. `POST /oauth2/invalidate_token` deletes
both; the orchestrator also deletes both directly, so cleanup does not depend on
that call succeeding.

| Event | Caller |
|---|---|
| Runtime file token is reissued (file list changed or token predates the file whitelist) | orchestrator deployment |
| Runtime is deleted | orchestrator runtime service |
| sourcecov addon is redeployed (new token is issued) | orchestrator addon deploy |
| sourcecov addon is deleted (the token is read back from the addon service group) | orchestrator addon service |

Manual revocation:

```sql
DELETE FROM `erda_token_compat` WHERE `token_hash` = SHA2('<access_token>', 256);
DELETE FROM `erda_token` WHERE `type` = 'OAuth2' AND `access_key` = '<access_token>';
```

## Why `OAUTH2_JWT_ALLOW_LEGACY_KEY` is gone

The switch accepted *any* token signed with the hardcoded constant, so anybody who
read the source could mint a token for any identity. The whitelist keeps the same
compatibility for the tokens that already exist, but it is per token and
revocable.

Key rotation never depended on the switch. Rotation works through the current and
previous keys, so removing it does not change rotation behaviour.

An older installation that still sets `OAUTH2_JWT_ALLOW_LEGACY_KEY` is unaffected
by it: the variable is no longer read, the whitelist is the only compatibility
path. Remove the leftover value when convenient.

## sourcecov addon token

The sourcecov addon receives an `orchestrator` token in its pod environment
(`CENTER_TOKEN`). It never expires, because the addon runs for months, and it is
bound to the organization through the `Org-ID` claim: the code-coverage
callbacks and the status query reject records that belong to another
organization.

The token is replaced on every addon deployment, so it is revoked right before
the new one is issued, and also when the addon is deleted through any of the
delete paths (routing delete, direct delete, failed deploy cleanup). See
[Revocation](#revocation) for what that removes.

## Rollback

- Code: revert the release commit; the previous image accepts the hardcoded key
  again, so every token keeps working with no data change.
- Data: `erda_token_compat` is only read by the new code. Leaving it in place or
  truncating it is safe for the old image. The migrations stay recorded in
  `schema_migration_history`, so a later upgrade does not run them again.
