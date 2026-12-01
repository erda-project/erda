# JWT Signing Key and Legacy Access Tokens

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
erda_token_compat(token_hash, client_id, created_at)
```

The whitelist has no expiry: runtime file tokens and sourcecov addon tokens are
long lived by design, so they stay usable until they are explicitly revoked.

The table is filled in two places, both idempotent:

- `.erda/migrations/openapi/20261202-create-token-compat-whitelist.sql` during
  `admin update`, before components restart;
- `erda-server` on every start, which also covers tokens issued while the release
  is rolling out.

Only tokens without a `kid` are whitelisted. Tokens signed by the platform key
are never added, so they still expire with the signing key.

## Revocation

A whitelist row is removed whenever the token itself is invalidated. Every
removal goes through `POST /oauth2/invalidate_token`, which deletes the
`erda_token` row and the whitelist row in one call:

| Event | Caller |
|---|---|
| Runtime file token is reissued (file list changed or token predates the file whitelist) | orchestrator deployment |
| Runtime is deleted | orchestrator runtime service |
| sourcecov addon is deleted (the token is read back from the addon service group) | orchestrator addon service |

Manual revocation:

```sql
DELETE FROM erda_token_compat WHERE token_hash = SHA2('<access_token>', 256);
```

## Why `OAUTH2_JWT_ALLOW_LEGACY_KEY` is gone

The switch accepted *any* token signed with the hardcoded constant, so anybody who
read the source could mint a token for any identity. The whitelist keeps the same
compatibility for the tokens that already exist, but it is per token and
revocable.

Key rotation never depended on the switch. Rotation works through the current and
previous keys, so removing it does not change rotation behaviour.

## Rollback

- Code: revert the release commit; the previous image accepts the hardcoded key
  again, so every token keeps working with no data change.
- Data: `erda_token_compat` is only read by the new code. Leaving it in place or
  truncating it is safe for the old image.
