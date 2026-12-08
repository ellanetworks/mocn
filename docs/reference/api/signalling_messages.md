---
description: RESTful API reference for the S1AP and NGAP signalling messages that Ella MOCN records.
---

# Signalling Messages

Each node records the S1AP and NGAP messages it exchanges with radios and with operator cores. A node returns only the messages it recorded.

A message that Ella MOCN received, or sent without receiving a message that caused it, is listed with the messages it sent because of it, its legs.

## List Signalling Messages

This path returns messages, newest first.

| Method | Path                          |
| ------ | ----------------------------- |
| GET    | `/api/v1/signalling-messages` |

### Query Parameters

| Name           | In    | Type   | Default | Allowed | Description |
| -------------- | ----- | ------ | ------- | ------- | ----------- |
| `page`         | query | int    | `1`     | `>= 1`  | 1-based page index. |
| `per_page`     | query | int    | `25`    | `1…100` | Number of items per page. |
| `start`        | query | string |         | RFC 3339 | Messages at or after this time. |
| `end`          | query | string |         | RFC 3339 | Messages before this time. |
| `protocol`     | query | string |         | `S1AP`, `NGAP` | Protocol of the message. |
| `side`         | query | string |         | `radio`, `core` | Side of the message. |
| `direction`    | query | string |         | `received`, `sent` | Direction of the message. |
| `message_type` | query | string |         | up to 128 characters | Message type, such as `InitialUEMessage`. |
| `radio`        | query | string |         | up to 128 characters | [Ref](radios.md#radio-ref) of a radio. Matches a message when the message or one of its legs is with this radio. |
| `operator`     | query | string |         |         | Name of an operator. Matches a message when the message or one of its legs is with this operator. |

### Response Fields

`items` holds the messages of the page, `page` and `per_page` echo the query, and `total_count` is the number of messages that match. Each message has:

| Field            | Type    | Description |
| ---------------- | ------- | ----------- |
| `id`             | integer | Message identity, used in paths. |
| `timestamp`      | string  | When Ella MOCN received or sent the message, RFC 3339. |
| `protocol`       | string  | `S1AP` or `NGAP`. |
| `message_type`   | string  | Message type, such as `InitialUEMessage`, or `UnknownMessage`. |
| `side`           | string  | `radio`: exchanged with a radio. `core`: exchanged with an MME or AMF. |
| `direction`      | string  | `received` or `sent` by Ella MOCN. |
| `local_address`  | string  | Ella MOCN's SCTP address. |
| `remote_address` | string  | The radio's or core's SCTP address. |
| `radio`          | string  | [Ref](radios.md#radio-ref) of the radio, or `null` when not known. |
| `radio_name`     | string  | Name the radio gave in its S1 Setup or NG Setup, while it is connected, or `null`. |
| `operator`       | string  | Name of the operator, or `null` when not known. |
| `legs`           | array   | Messages Ella MOCN sent because of this one, oldest first, each with the fields above except `legs`. |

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
        "total_count": 1
    }
}
```

## Get a Signalling Message

This path returns a message and its legs, each raw and decoded. The `id` of a leg returns the message the leg belongs to.

| Method | Path                               |
| ------ | ---------------------------------- |
| GET    | `/api/v1/signalling-messages/{id}` |

### Path Parameters

| Name | Type    | Description |
| ---- | ------- | ----------- |
| `id` | integer | `id` of the message or of one of its legs. |

### Response Fields

The fields of a message in [List Signalling Messages](#list-signalling-messages). The message and each leg also have:

| Field     | Type   | Description |
| --------- | ------ | ----------- |
| `raw`     | string | The message as encoded on the wire, in base64. |
| `decoded` | object | The decoded message. |

## Delete All Signalling Messages

This path deletes all the messages the node recorded.

| Method | Path                          |
| ------ | ----------------------------- |
| DELETE | `/api/v1/signalling-messages` |

## Get the Signalling Message Settings

This path returns the settings, which apply to every node, and the size of the messages this node stores.

| Method | Path                                   |
| ------ | -------------------------------------- |
| GET    | `/api/v1/signalling-messages/settings` |

### Response Fields

| Field            | Type    | Description |
| ---------------- | ------- | ----------- |
| `enabled`        | boolean | Whether messages are recorded. Default `true`. |
| `retention_days` | integer | Days a message is kept. Default `7`. |
| `max_size_gb`    | integer | Size of the stored messages of a node, in GiB, above which the oldest are deleted. Default `10`. |
| `stored_bytes`   | integer | Size of the stored messages of this node. |

### Sample Response

```json
{
    "result": {
        "enabled": true,
        "retention_days": 7,
        "max_size_gb": 10,
        "stored_bytes": 168820111
    }
}
```

## Update the Signalling Message Settings

This path replaces the settings.

| Method | Path                                   |
| ------ | -------------------------------------- |
| PUT    | `/api/v1/signalling-messages/settings` |

### Request Body

| Field            | Type    | Allowed   | Description |
| ---------------- | ------- | --------- | ----------- |
| `enabled`        | boolean |           | Whether messages are recorded. |
| `retention_days` | integer | `1…365`   | Days a message is kept. |
| `max_size_gb`    | integer | `1…1000`  | Size of the stored messages of a node, in GiB, above which the oldest are deleted. |

### Sample Request

```json
{
    "enabled": true,
    "retention_days": 7,
    "max_size_gb": 10
}
```

### Response Fields

The fields of [Get the Signalling Message Settings](#get-the-signalling-message-settings).
