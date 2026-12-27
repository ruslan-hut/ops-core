# Signing in to company services through OpsCore (OpenID Connect)

A company service (a warehouse service, for example) keeps no passwords and no user list of
its own: people sign in with their OpsCore account, and an OpsCore admin
decides who may enter the service and with which of its roles. Someone 1C
deactivates is deactivated in OpsCore, and their session in every service
ends at the next token refresh — 15 minutes at the latest.

OpsCore is the OpenID Provider; the service is a confidential client using the
authorization-code flow with PKCE.

## 1. Server: the signing key (once per installation)

Service tokens are signed **ES256** with a key that never leaves the server.
OpsCore's own HS256 secret is never given to a service.

```bash
sudo openssl ecparam -name prime256v1 -genkey -noout -out /etc/conf/opscore-oidc-1.pem
sudo chown opscore: /etc/conf/opscore-oidc-1.pem && sudo chmod 600 /etc/conf/opscore-oidc-1.pem
sudo systemctl restart opscore-api
```

`oidc.key_files` in `/etc/conf/opscore.yml` (rendered from `api/opscore.yml`)
lists the key files. Without a readable key OIDC is off (`oidc.disabled` /
`oidc.keys` in the log) and the admin screen says so; the rest of OpsCore runs.

**Rotation.** Generate `opscore-oidc-2.pem`, put it **first** in
`key_files`, keep `-1` after it, restart: new tokens are signed by the new key,
tokens of the old one still verify. After `oidc.access_ttl` (15 min) the old
file can be dropped from the list. A retired key may also be kept as its public
half only (`openssl ec -in old.pem -pubout`). The `kid` is the key's RFC 7638
thumbprint — nothing to configure.

## 2. Admin: register the service and give access

Administration → **Access to services** (`/admin/services`), system admins only.

1. **New service**: `client_id` (3–40 chars, `a-z 0-9 -`, starts with a letter,
   permanent), name (shown on the sign-in page), redirect URIs (one a line,
   matched exactly; `https`, or `http://localhost` for development), roles —
   a code (`a-z 0-9 _`) with its name in Ukrainian and English
   (a warehouse service: `admin`, `teamlead`, `manager`).
2. The **client secret** is shown once, right after creating or re-issuing it.
   Put it into the service's config; OpsCore keeps only its hash. Re-issuing
   stops the old secret at once.
3. **People with access**: pick a person and a role → *Grant access*. Change
   the role in the row; *Revoke access* removes it. A role somebody holds
   can't be removed from the service's list.
4. A person's card (`/admin/users/:id`) lists their services.

Grants, role changes, revocations and every sign-in (ok, no access,
deactivated account, wrong password) are in the service's **journal** (kept a
year; never a token). Changes to the service itself are in the administration
journal.

## 3. Service developer: the protocol

Issuer: `https://ops.example.com/api/v1/oauth`
Discovery: `{issuer}/.well-known/openid-configuration` (any standard OIDC library
configures itself from it).

| | |
|---|---|
| authorization endpoint | `{issuer}/authorize` |
| token endpoint | `{issuer}/token` — `client_secret_basic` only |
| JWKS | `{issuer}/jwks` (cache ≤ 5 min; refetch on an unknown `kid`) |
| revocation | `{issuer}/revoke` (RFC 7009, `client_secret_basic`) |

**Authorize.** `response_type=code`, `client_id`, `redirect_uri` (exactly as
registered), `scope` containing `openid` (`openid profile email`), `state`,
`nonce`, `code_challenge` + `code_challenge_method=S256` — PKCE is required
for services too. The person sees the OpsCore sign-in form. Answers on the
redirect URI:

- `?code=…&state=…` — exchange within 2 minutes, once.
- `?error=access_denied&state=…` — right password, but the account is not
  active or has no access to this service. Show "ask your OpsCore admin".
- `?error=invalid_request|invalid_scope|unsupported_response_type` — a bug in
  the request.

An unknown `client_id`, a redirect URI that isn't registered, or a service
switched off never redirect — the person gets an OpsCore error page.

**Token.** `POST {issuer}/token`, `Authorization: Basic base64(client_id:secret)`,
form `grant_type=authorization_code&code=…&redirect_uri=…&code_verifier=…`.

```json
{ "access_token": "…", "token_type": "Bearer", "expires_in": 900,
  "id_token": "…", "refresh_token": "…", "scope": "openid profile email" }
```

**Refresh.** Same endpoint and auth, `grant_type=refresh_token&refresh_token=…`.
Every refresh checks that the account is still active, its sessions were not
revoked (password change, deactivation in 1C, admin's "end sessions") and the
access to the service is still granted — and the new tokens carry the role as
it is **now**. The refresh token **rotates**: the one you sent is spent, keep
the new one (a spent token is refused, so a copy taken earlier is useless).
Any "no" is `400 invalid_grant`: drop the session and send the
person to sign in again. Refresh at the latest when the access token expires;
that bounds how long a revoked person keeps working.

**Sign-out.** `POST {issuer}/revoke`, Basic auth, `token=<refresh_token>` →
`200` always. Access tokens are not revocable; they are short.

**Errors** on token/revoke follow RFC 6749 §5.2 (`{"error","error_description"}`):
`401 invalid_client` (wrong or missing secret, service off), `400
invalid_grant` (code used/expired/foreign, PKCE mismatch, refresh refused),
`400 invalid_request`, `400 unsupported_grant_type`.

### Claims

Both tokens are JWTs signed ES256 with `kid` in the header. Verify signature,
`iss`, `aud` (= your `client_id`) and `exp`; for the id_token also `nonce`.

`id_token` (header `typ: JWT`):

| claim | value |
|---|---|
| `iss` | `https://ops.example.com/api/v1/oauth` |
| `sub` | the person's OpsCore user id — stable, use it as your key |
| `aud` | `["<your client_id>"]` — an array of one, as OIDC allows; libraries check membership |
| `iat`, `exp` | issue time; `exp` = `iat` + 15 min |
| `nonce` | from the authorize request (absent in id_tokens from a refresh) |
| `email`, `name` | as in OpsCore |
| `onec_ref` | the 1C employee ref (`Сотрудники.Ref_Key`), when linked |
| `role` | the person's role in **this** service (a code from its list) |

Access token (header `typ: at+jwt`): `iss`, `sub`, `aud`, `client_id`, `role`,
`iat`, `exp`, `jti`. It is meant for the service's own API (or for the service
to read the role from); it gives nothing on the OpsCore API. An API that
accepts it as a bearer token must also require `typ: at+jwt`: the id_token has
the same issuer, key and audience, and must not pass as an access token.

Not yet: single sign-on across services without the password form (a browser
session at OpsCore), `end_session_endpoint`, `userinfo_endpoint`, consent
screens — services are internal.
