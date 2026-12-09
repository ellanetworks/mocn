---
description: RESTful API reference for the user-plane traffic history of Ella MOCN.
---

# Traffic

The traffic history records how much user-plane traffic Ella MOCN relays for each operator, PLMN and radio, hour by hour.

## Get the Traffic History

This path returns the traffic over a time range, either as one total per group or as a time series.

| Method | Path              |
| ------ | ----------------- |
| GET    | `/api/v1/traffic` |

### Query Parameters

| Name          | Type   | Description |
| ------------- | ------ | ----------- |
| `start`       | string | Start of the time range. Defaults to 7 days before the end. |
| `end`         | string | End of the time range. Defaults to now. |
| `step`        | string | `hour` or `day` to get a time series. Leave it out to get totals. |
| `group_by`    | string | `operator` (the default), `plmn`, `radio` or `none`. |
| `operator`    | string | Only include this operator. Can be repeated. |
| `operator_id` | int    | Only include the operator with this ID, which also works for deleted operators. Can be repeated. |
| `plmn`        | string | Only include this PLMN, such as `00101`. Can be repeated. |
| `radio`       | string | Only include this [radio](radios.md#radio-ref). Can be repeated. |

### Response Fields

| Field                               | Type    | Description |
| ----------------------------------- | ------- | ----------- |
| `start`                             | string  | Start of the time range. |
| `end`                               | string  | End of the time range. |
| `step`                              | string  | `hour` or `day`, when the result is a time series. |
| `rows[].time`                       | string  | Start of the hour or day, when the result is a time series. |
| `rows[].operator`                   | object  | The operator's ID, name, and whether it was deleted. |
| `rows[].plmn`                       | object  | The PLMN, when grouped by PLMN. |
| `rows[].radio`                      | object  | The radio's ref and name, when grouped by radio. |
| `rows[].uplink_bytes`               | int     | Bytes received from radios. |
| `rows[].downlink_bytes`             | int     | Bytes received from operators. |
| `rows[].uplink_packets`             | int     | Packets received from radios. |
| `rows[].downlink_packets`           | int     | Packets received from operators. |
| `rows[].forwarded_uplink_bytes`     | int     | Bytes forwarded during handovers, received from radios. |
| `rows[].forwarded_downlink_bytes`   | int     | Bytes forwarded during handovers, received from operators. |
| `rows[].forwarded_uplink_packets`   | int     | Packets forwarded during handovers, received from radios. |
| `rows[].forwarded_downlink_packets` | int     | Packets forwarded during handovers, received from operators. |

### Sample Response

```json
{
    "result": {
        "start": "2026-12-02T00:00:00Z",
        "end": "2026-12-09T00:00:00Z",
        "step": "day",
        "rows": [
            {
                "time": "2026-12-02T00:00:00Z",
                "operator": {
                    "id": 3,
                    "name": "Operator A",
                    "deleted": false
                },
                "uplink_bytes": 1200000000,
                "downlink_bytes": 9800000000,
                "uplink_packets": 1500000,
                "downlink_packets": 7300000,
                "forwarded_uplink_bytes": 0,
                "forwarded_downlink_bytes": 52000,
                "forwarded_uplink_packets": 0,
                "forwarded_downlink_packets": 40
            }
        ]
    }
}
```

## Delete the Traffic History

This path deletes the traffic history.

| Method | Path              |
| ------ | ----------------- |
| DELETE | `/api/v1/traffic` |

## Get the Traffic History Settings

This path returns the traffic history settings.

| Method | Path                       |
| ------ | -------------------------- |
| GET    | `/api/v1/traffic/settings` |

### Response Fields

| Field            | Type | Description |
| ---------------- | ---- | ----------- |
| `retention_days` | int  | Number of days of traffic to keep. |

### Sample Response

```json
{
    "result": {
        "retention_days": 90
    }
}
```

## Update the Traffic History Settings

This path updates the traffic history settings.

| Method | Path                       |
| ------ | -------------------------- |
| PUT    | `/api/v1/traffic/settings` |

### Request Body

| Field            | Type | Description |
| ---------------- | ---- | ----------- |
| `retention_days` | int  | Number of days of traffic to keep. |

### Sample Request

```json
{
    "retention_days": 90
}
```
