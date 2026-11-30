---
description: RESTful API reference for the radio allowlist of Ella MOCN.
---

# Radio Allowlist

The radio allowlist holds the entries that radios must match to connect. A radio matches an entry when its identity, addresses, PLMNs and TACs are all within the entry. A new database has one entry, `any`, that matches every radio.

## List the Radio Allowlist

This path returns the entries, `any` first, then sorted by ref.

| Method | Path                      |
| ------ | ------------------------- |
| GET    | `/api/v1/radio-allowlist` |

### Query Parameters

| Name       | In    | Type | Default | Allowed | Description |
| ---------- | ----- | ---- | ------- | ------- | ----------- |
| `page`     | query | int  | `1`     | `>= 1`  | 1-based page index. |
| `per_page` | query | int  | `25`    | `1…100` | Number of items per page. |

### Response Fields

`items` holds the entries of the page, `page` and `per_page` echo the query, and `total_count` is the number of entries. Each entry has:

| Field           | Type    | Description |
| --------------- | ------- | ----------- |
| `ref`           | string  | `any`, or the [ref](radios.md#radio-ref) of the radio. |
| `any_radio`     | boolean | Whether the entry matches any radio. |
| `type`          | string  | `eNB` or `gNB`. Absent when `any_radio` is `true`. |
| `global_enb_id` | object  | Global eNB ID, as in [Radios](radios.md#response-fields). Absent for a gNB and for `any`. |
| `global_gnb_id` | object  | Global gNB ID, as in [Radios](radios.md#response-fields). Absent for an eNB and for `any`. |
| `addresses`     | array   | IP addresses and prefixes the radio connects from. Empty: any address. |
| `plmns`         | array   | PLMNs the radio broadcasts, each with `mcc` and `mnc`. Empty: any PLMN. |
| `tacs`          | array   | TACs the radio announces: 6 lower-case hexadecimal digits. Empty: any TAC. |

### Sample Response

```json
{
    "result": {
        "items": [
            {"ref": "any", "any_radio": true, "addresses": [], "plmns": [], "tacs": []},
            {
                "ref": "eNB:001-01:MacroeNB-0019b",
                "any_radio": false,
                "type": "eNB",
                "global_enb_id": {"plmn": {"mcc": "001", "mnc": "01"}, "enb_id_type": "macro", "enb_id": 411},
                "addresses": ["10.0.1.0/24"],
                "plmns": [{"mcc": "001", "mnc": "01"}],
                "tacs": ["000001"]
            }
        ],
        "page": 1,
        "per_page": 25,
        "total_count": 2
    }
}
```

## Get an Allowlist Entry

| Method | Path                            |
| ------ | ------------------------------- |
| GET    | `/api/v1/radio-allowlist/{ref}` |

### Path Parameters

| Name  | Type   | Description |
| ----- | ------ | ----------- |
| `ref` | string | `ref` of the entry, URL-encoded. |

### Response Fields

The fields of an entry in [List the Radio Allowlist](#list-the-radio-allowlist).

## Create an Allowlist Entry

This path returns the entry as [Get an Allowlist Entry](#get-an-allowlist-entry) returns it.

| Method | Path                      |
| ------ | ------------------------- |
| POST   | `/api/v1/radio-allowlist` |

### Request Body

| Field           | Type    | Required | Description |
| --------------- | ------- | -------- | ----------- |
| `any_radio`     | boolean | No       | Default `false`. Exactly one of `any_radio` set to `true`, `global_enb_id` and `global_gnb_id`. At most one entry has `any_radio` set to `true`. |
| `global_enb_id` | object  | No       | `plmn`, `enb_id_type` (`macro`, `home`, `short_macro` or `long_macro`) and `enb_id`. |
| `global_gnb_id` | object  | No       | `plmn`, `gnb_id` and `bit_length` (`22` to `32`). |
| `addresses`     | array   | No       | 0 to 16 IP addresses or prefixes, without host bits, not overlapping. |
| `plmns`         | array   | No       | 0 to 12 PLMNs, each listed once. |
| `tacs`          | array   | No       | 0 to 256 TACs, 6 hexadecimal digits each, each listed once. At most `00ffff` for an eNB. |

### Sample Request

```json
{
    "global_gnb_id": {"plmn": {"mcc": "001", "mnc": "01"}, "gnb_id": 1, "bit_length": 22},
    "addresses": ["10.0.2.7"],
    "plmns": [{"mcc": "001", "mnc": "01"}],
    "tacs": ["000001"]
}
```

## Update an Allowlist Entry

This path replaces `addresses`, `plmns` and `tacs`, with the rules of [Create an Allowlist Entry](#create-an-allowlist-entry), and returns the entry the same way.

| Method | Path                            |
| ------ | ------------------------------- |
| PUT    | `/api/v1/radio-allowlist/{ref}` |

### Sample Request

```json
{
    "addresses": [],
    "plmns": [{"mcc": "001", "mnc": "01"}],
    "tacs": ["000001", "000002"]
}
```

## Delete an Allowlist Entry

| Method | Path                            |
| ------ | ------------------------------- |
| DELETE | `/api/v1/radio-allowlist/{ref}` |

### Sample Response

```json
{
    "result": {
        "message": "Radio removed from the allowlist"
    }
}
```
