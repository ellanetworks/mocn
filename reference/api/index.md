# API

## Authentication

Requests send a token in the `Authorization` header:

```
Authorization: Bearer <token>
```

The token is either:

- an access token, from [log in](<https://docs.ellanetworks.com/mocn/reference/api/auth/index.md#log-in>), [refresh the access token](<https://docs.ellanetworks.com/mocn/reference/api/auth/index.md#refresh-the-access-token>) or [initialize](<https://docs.ellanetworks.com/mocn/reference/api/initialize/index.md>), valid for 15 minutes;
- an [API token](<https://docs.ellanetworks.com/mocn/reference/api/users/index.md#create-an-api-token>), which starts with `ellamocn_`.

An API token cannot manage users, change its user's password, create API tokens, update the single sign-on settings, rotate the encryption keys or restore a backup.

These paths take no token: `GET /api/v1/livez`, `GET /api/v1/readyz`, `GET /api/v1/status`, `GET /api/v1/metrics`, `GET /api/v1/openapi.yaml`, `POST /api/v1/init`, `POST /api/v1/auth/login`, `/refresh` and `/logout`, and `GET /api/v1/auth/oidc`, `/oidc/login` and `/oidc/callback`.

### Roles

| Role | `role_id` | Allows |
| --- | --- | --- |
| Admin | `1` | Everything, including [encryption](<https://docs.ellanetworks.com/mocn/reference/api/encryption/index.md>) and [backups](<https://docs.ellanetworks.com/mocn/reference/api/backup/index.md>). |
| Read Only | `2` | Viewing the network, without the content of signalling messages. |
| Network Manager | `3` | Managing the network. |

## Responses

Ella MOCN's API responses are JSON objects. A successful response carries a `result`:

```
{
    "result": "Result content"
}
```

A failed response carries an `error`:

```
{
    "error": "Error message"
}
```

`GET /api/v1/livez`, `GET /api/v1/metrics` and `GET /api/v1/openapi.yaml` do not return JSON.

Times are RFC 3339, in UTC.

## OpenAPI Specification

The full API is described by an [OpenAPI 3.1](<https://spec.openapis.org/oas/v3.1.0>) specification embedded in the binary. Fetch it from any running Ella MOCN instance:

```
GET /api/v1/openapi.yaml
```

## Status codes

- 200 - Success.
- 201 - Created.
- 204 - No content.
- 400 - Bad request.
- 401 - Missing, invalid or expired token.
- 403 - Not allowed for the role or the token.
- 404 - Not found.
- 405 - Method not allowed.
- 409 - Conflict.
- 429 - Too many requests. `Retry-After` is the seconds to wait.
- 500 - Internal server error.
- 502 - The identity provider cannot be reached or used. See [Update the OIDC settings](<https://docs.ellanetworks.com/mocn/reference/api/oidc/index.md#update-the-oidc-settings>).
- 503 - Not ready, see [Check readiness](<https://docs.ellanetworks.com/mocn/reference/api/status/index.md#check-readiness>), or [locked](<https://docs.ellanetworks.com/mocn/explanation/encryption_at_rest/index.md#locked-state>). When locked, `Retry-After` is the seconds to wait.
