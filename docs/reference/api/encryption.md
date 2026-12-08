---
description: RESTful API reference for the encryption keys of Ella MOCN.
---

# Encryption

## Rotate the Keys

This path rotates the [encryption keys](../../explanation/encryption_at_rest.md).

| Method | Path                         |
| ------ | ---------------------------- |
| POST   | `/api/v1/encryption/rotate`  |

### Sample Response

```json
{
    "result": {
        "message": "Encryption keys rotated"
    }
}
```
