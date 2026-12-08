---
description: RESTful API reference for backing up and restoring Ella MOCN.
---

# Backup

A backup holds every operator, radio, user and setting, with secrets encrypted.

## Back Up

This path returns a backup of the database.

| Method | Path             |
| ------ | ---------------- |
| GET    | `/api/v1/backup` |

### Response

A gzipped tar archive, with `Content-Type: application/gzip` and its file name in `Content-Disposition`, such as `mocn-backup-20261104T120000Z.tar.gz`.

| File            | Description |
| --------------- | ----------- |
| `manifest.json` | Format, schema version and time of the backup. |
| `SHA256SUMS`    | SHA-256 checksums of `mocn.db` and `manifest.json`. |
| `mocn.db`       | The database. |

## Restore

This path replaces every operator, radio, user and setting with those of a backup.

| Method | Path              |
| ------ | ----------------- |
| POST   | `/api/v1/restore` |

### Request Body

An archive from [Back Up](#back-up), with `Content-Type: application/gzip`.

### Sample Response

```json
{
    "result": {
        "message": "Backup restored successfully"
    }
}
```
