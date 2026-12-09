---
description: RESTful API reference for the S1AP and NGAP signalling messages that Ella MOCN records.
---

# Signalling Messages

A signalling message is an S1AP or NGAP message that Ella MOCN exchanged with a radio or an operator core.

## List Signalling Messages

This path returns the signalling messages, newest first.

| Method | Path                          |
| ------ | ----------------------------- |
| GET    | `/api/v1/signalling-messages` |

### Query Parameters

| Name           | Type   | Description |
| -------------- | ------ | ----------- |
| `page`         | int    | Page number. |
| `per_page`     | int    | Messages per page. |
| `start`        | string | Earliest time, RFC 3339. |
| `end`          | string | Latest time, RFC 3339. |
| `protocol`     | string | `S1AP` or `NGAP`. |
| `side`         | string | `radio` or `core`. |
| `direction`    | string | `received` or `sent`. |
| `flow`         | string | `uplink` (towards the operator) or `downlink` (towards the radio). |
| `message_type` | string | Message type. |
| `radio`        | string | [Ref](radios.md#radio-ref) of a radio. |
| `operator`     | string | Name of an operator. |

### Response Fields

| Field                    | Type    | Description |
| ------------------------ | ------- | ----------- |
| `items[].id`             | int     | ID. |
| `items[].timestamp`      | string  | Time, RFC 3339. |
| `items[].protocol`       | string  | `S1AP` or `NGAP`. |
| `items[].message_type`   | string  | Message type. |
| `items[].side`           | string  | `radio` or `core`. |
| `items[].direction`      | string  | `received` or `sent`. |
| `items[].local_address`  | string  | Ella MOCN's SCTP address. |
| `items[].remote_address` | string  | Peer's SCTP address. |
| `items[].radio`          | string  | [Ref](radios.md#radio-ref) of the radio, or `null`. |
| `items[].radio_name`     | string  | Name of the radio, or `null`. |
| `items[].operator`       | string  | Name of the operator, or `null`. |
| `items[].legs`           | array   | Messages Ella MOCN sent because of this one, with the same fields. |
| `page`                   | int     | Page number. |
| `per_page`               | int     | Messages per page. |
| `total_count`            | int     | Number of matching messages, up to 10,000. |
| `total_count_capped`     | boolean | Whether more than 10,000 messages match. |

### Sample Response

```json
{
    "result": {
        "items": [
            {
                "id": 81723,
                "timestamp": "2026-12-08T15:04:05.123Z",
                "protocol": "S1AP",
                "message_type": "InitialUEMessage",
                "side": "radio",
                "direction": "received",
                "local_address": "10.0.0.5:36412",
                "remote_address": "10.0.1.20:36412",
                "radio": "eNB:001-01:MacroeNB-0019b",
                "radio_name": "enb-north",
                "operator": null,
                "legs": [
                    {
                        "id": 81724,
                        "timestamp": "2026-12-08T15:04:05.124Z",
                        "protocol": "S1AP",
                        "message_type": "InitialUEMessage",
                        "side": "core",
                        "direction": "sent",
                        "local_address": "10.1.0.5:40121",
                        "remote_address": "10.1.0.10:36412",
                        "radio": null,
                        "radio_name": null,
                        "operator": "Operator A"
                    }
                ]
            }
        ],
        "page": 1,
        "per_page": 25,
        "total_count": 1,
        "total_count_capped": false
    }
}
```

## Get a Signalling Message

This path returns a signalling message and its legs, raw and decoded.

| Method | Path                               |
| ------ | ---------------------------------- |
| GET    | `/api/v1/signalling-messages/{id}` |

### Response Fields

The fields of [List Signalling Messages](#list-signalling-messages), plus, for the message and each leg:

| Field     | Type   | Description |
| --------- | ------ | ----------- |
| `raw`     | string | Encoded message, base64. |
| `decoded` | object | Decoded message. |

## Delete All Signalling Messages

This path deletes the signalling messages.

| Method | Path                          |
| ------ | ----------------------------- |
| DELETE | `/api/v1/signalling-messages` |

## Get the Signalling Message Settings

This path returns the signalling message settings.

| Method | Path                                   |
| ------ | -------------------------------------- |
| GET    | `/api/v1/signalling-messages/settings` |

### Response Fields

| Field            | Type    | Description |
| ---------------- | ------- | ----------- |
| `enabled`        | boolean | Whether messages are recorded. |
| `retention_days` | int     | Days a message is kept. |
| `max_size_gb`    | int     | Maximum size of the stored messages, in GiB. |
| `stored_bytes`   | int     | Size of the stored messages, in bytes. |

### Sample Response

```json
{
    "result": {
        "enabled": true,
        "retention_days": 7,
        "max_size_gb": 40,
        "stored_bytes": 16882011136
    }
}
```

## Update the Signalling Message Settings

This path updates the signalling message settings.

| Method | Path                                   |
| ------ | -------------------------------------- |
| PUT    | `/api/v1/signalling-messages/settings` |

### Request Body

| Field            | Type    | Description |
| ---------------- | ------- | ----------- |
| `enabled`        | boolean | Whether messages are recorded. |
| `retention_days` | int     | Days a message is kept. |
| `max_size_gb`    | int     | Maximum size of the stored messages, in GiB. |

### Sample Request

```json
{
    "enabled": true,
    "retention_days": 7,
    "max_size_gb": 40
}
```
