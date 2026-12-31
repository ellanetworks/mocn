# Status

## Get the Status

This path returns the status of the MOCN.

| Method | Path |
| --- | --- |
| GET | `/api/v1/status` |

### Response Fields

| Field | Type | Description |
| --- | --- | --- |
| `version` | string | Version. |
| `revision` | string | Git commit of the build. Empty in development builds. |
| `initialized` | boolean | Whether the first user exists. See [Initialize](<https://docs.ellanetworks.com/mocn/reference/api/initialize/index.md>). |
| `user_plane_aggregation` | boolean | Whether operators can use user-plane aggregation: `ran.user_plane.enabled` in the configuration file. |
| `encryption_key` | string | Where the [encryption key](<https://docs.ellanetworks.com/mocn/explanation/encryption_at_rest/index.md#the-encryption-key>) is: `file`, a key file, or `pkcs11`, an HSM. The `encryption.key.type` of the [configuration file](<https://docs.ellanetworks.com/mocn/reference/config_file/index.md>). |
| `encryption_locked` | boolean | Whether Ella MOCN is [locked](<https://docs.ellanetworks.com/mocn/explanation/encryption_at_rest/index.md#locked-state>): it cannot use its encryption key. |

### Sample Response

```
{
    "result": {
        "version": "v0.0.1",
        "revision": "",
        "initialized": true,
        "user_plane_aggregation": false,
        "encryption_key": "file",
        "encryption_locked": false
    }
}
```

## Check Liveness

This path returns whether the MOCN is alive.

| Method | Path |
| --- | --- |
| GET | `/api/v1/livez` |

## Check Readiness

This path returns whether the MOCN is ready to receive traffic.

| Method | Path |
| --- | --- |
| GET | `/api/v1/readyz` |

### Checks

| Name | Passes when |
| --- | --- |
| `database` | The database answers. |

### Response Fields

| Field | Type | Description |
| --- | --- | --- |
| `ready` | boolean | Whether every check passes. |
| `checks` | array | The checks, in order. |
| `checks[].name` | string | Name of the check. |
| `checks[].ok` | boolean | Whether it passes. |
| `checks[].detail` | string | Why it fails. Empty when it passes. |

### Sample Response

```
{
    "result": {
        "ready": true,
        "checks": [
            {"name": "database", "ok": true, "detail": ""}
        ]
    }
}
```
