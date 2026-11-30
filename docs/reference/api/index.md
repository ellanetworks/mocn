---
description: RESTful API reference for managing Ella MOCN.
---

# API

## Authentication

Requests send a token in the `Authorization` header:

```
Authorization: Bearer <token>
```

The token is either:

- an access token, from [log in](auth.md#log-in), [refresh the access token](auth.md#refresh-the-access-token) or [initialize](initialize.md), valid for 15 minutes;
- an [API token](users.md#create-an-api-token), which starts with `ellamocn_`.

These paths take no token: `GET /api/v1/livez`, `GET /api/v1/readyz`, `GET /api/v1/status`, `GET /api/v1/metrics`, `GET /api/v1/openapi.yaml`, `POST /api/v1/init`, `POST /api/v1/auth/login`, `/refresh` and `/logout`, and `GET /api/v1/auth/oidc`, `/oidc/login` and `/oidc/callback`.

### Roles

| Role            | `role_id` | Allows |
| --------------- | --------- | ------ |
| Admin           | `1`       | Everything. |
| Read Only       | `2`       | Reading [operators](operators.md), [radios](radios.md) and [UE connections](ue_connections.md). |
| Network Manager | `3`       | Read Only, plus creating, updating and deleting operators, except choosing the PWS operator. |

Only an Admin manages [users](users.md) and [single sign-on](oidc.md), chooses the PWS operator, and reads [profiles](pprof.md). Every user reads its own user, changes its own password, and manages its own API tokens.

An API token has the role of its user, but cannot create API tokens, change a password, manage users, or update the [single sign-on](oidc.md#update-the-oidc-settings) settings.

## Responses

Ella MOCN's API responses are JSON objects. A successful response carries a `result`:

```json
{
    "result": "Result content"
}
```

A failed response carries an `error`:

```json
{
    "error": "Error message"
}
```

`GET /api/v1/livez` answers 204 with no body, and `POST /api/v1/auth/logout` too, except for a [single sign-on session](auth.md#log-out). `GET /api/v1/readyz` answers 200 when ready and 503 when not, with the same body in both cases. `GET /api/v1/metrics` returns text in the [Prometheus exposition format](https://prometheus.io/docs/instrumenting/exposition_formats/#text-format-details), `GET /api/v1/openapi.yaml` returns YAML, and unknown paths and methods answer in plain text.

Times are RFC 3339, in UTC.

## OpenAPI Specification

The full API is described by an [OpenAPI 3.1](https://spec.openapis.org/oas/v3.1.0) specification embedded in the binary. Fetch it from any running Ella MOCN instance:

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
- 502 - The identity provider cannot be reached or used. See [Update the OIDC settings](oidc.md#update-the-oidc-settings).
- 503 - Not ready. See [Check readiness](status.md#check-readiness).
