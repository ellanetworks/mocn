---
description: RESTful API reference for the Prometheus metrics of Ella MOCN.
---

# Metrics

## Get Metrics

This path returns the [metrics](../observability.md#metrics) of the MOCN in the [Prometheus exposition format](https://prometheus.io/docs/instrumenting/exposition_formats/).

| Method | Path              |
| ------ | ----------------- |
| GET    | `/api/v1/metrics` |

### Sample Response

```
# HELP ellamocn_ue_connections UE-associated logical S1-connections (TS 36.413 clause 3.1) and NG-connections relayed, by interface (s1, ng) and operator.
# TYPE ellamocn_ue_connections gauge
ellamocn_ue_connections{interface="ng",operator="Operator A"} 12
ellamocn_ue_connections{interface="s1",operator="Operator A"} 34
```
