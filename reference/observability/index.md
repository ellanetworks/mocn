# Observability

Ella MOCN supports four observability pillars: Logs, Metrics, Traces and Profiles.

## Logs

Ella MOCN writes its logs to standard output, one JSON object per line, at the level of `logging.level` in the [configuration file](<https://docs.ellanetworks.com/mocn/reference/config_file/index.md>): `debug`, `info`, `warn` or `error`.

| Field | Description |
| --- | --- |
| `ts` | Time of the event. |
| `level` | `debug`, `info`, `warn` or `error`. |
| `msg` | What happened. |
| `trace_id` | Trace ID of the span the event happened in, as 32 hex digits. Absent outside a span. |
| `span_id` | Span ID of the span the event happened in, as 16 hex digits. Absent outside a span. |
| `trace_flags` | W3C trace flags of that span, as 2 hex digits: `01` when sampled. Absent outside a span. |

Other fields depend on the event.

### Audit events

Audit events are logs at level `info` with `msg` set to `audit event`.

| Field | Description |
| --- | --- |
| `action` | What was done, such as `auth_login`, `auth_oidc_login` or `create_operator`. |
| `actor` | Email of the user who did it. Empty when unknown. |
| `ip` | Address the request came from. |
| `details` | What was done, in words. |

## Metrics

Ella MOCN exposes Prometheus metrics at [`GET /api/v1/metrics`](<https://docs.ellanetworks.com/mocn/reference/api/metrics/index.md>).

| Metric | Type | Labels | Description |
| --- | --- | --- | --- |
| `ellamocn_radio_admission` | Gauge | `interface`, `admission` (`allowed`, `any_radio`, `not_listed`, `address_not_allowed`, `plmn_not_allowed`, `tac_not_allowed`) | Radios with an S1 or NG Setup, by the [radio allowlist](<https://docs.ellanetworks.com/mocn/reference/api/radio_allowlist/index.md>) entry their last setup matched (`allowed`: their own entry; `any_radio`: the Any radio entry), or why none matched. |
| `ellamocn_radio_associations` | Gauge | `interface`, `state` (`connected`, `up`, `setup_failed`) | Radios connected, by state: `connected` before the S1 or NG Setup, `up` after, `setup_failed` after Ella MOCN rejected the last S1 or NG Setup. |
| `ellamocn_core_associations` | Gauge | `interface`, `operator`, `state` (`disconnected`, `connected`, `up`, `setup_failed`) | Associations to MMEs and AMFs, by operator and state. |
| `ellamocn_core_overloaded` | Gauge | `interface`, `operator` | MMEs and AMFs reporting overload, by operator. |
| `ellamocn_setup_attempts_total` | Counter | `interface`, `side` (`radio`, `core`), `result` (`success`, `failure`, `timeout`, `unknown_plmn`, `not_allowed`, …) | S1 and NG Setup attempts from radios (`radio`) and to MMEs and AMFs (`core`), by result. |
| `ellamocn_initial_ue_messages_total` | Counter | `interface`, `result` (`relayed`, `unknown_plmn`, `no_mme`, `no_amf`, `rejected`, `invalid`, `error`) | New UE connections from radios, by result. |
| `ellamocn_paging_messages_total` | Counter | `interface`, `result` (`relayed`, `no_radio`, `invalid`) | Paging messages from MMEs and AMFs, by result. |
| `ellamocn_overload_messages_total` | Counter | `interface`, `procedure` (`overload_start`, `overload_stop`), `result` (`relayed`, `no_radio`, `ignored`, `invalid`) | Overload start and stop messages from MMEs and AMFs, by result. |
| `ellamocn_handover_messages_total` | Counter | `interface`, `procedure` (`handover_request`, `path_switch_request`), `result` (`relayed`, `no_radio`, `no_mme`, `no_amf`, `invalid`, `error`) | Handover and path switch requests, by result. |
| `ellamocn_pws_messages_total` | Counter | `interface`, `procedure` (`write_replace_warning`, `kill`, `pws_cancel`, `pws_restart_indication`, `pws_failure_indication`), `result` (`relayed`, `no_radio`, `timeout`, …) | Public warning requests from MMEs and AMFs and indications from radios, by result. |
| `ellamocn_signalling_messages_recorded_total` | Counter | `protocol` (`S1AP`, `NGAP`), `side` (`radio`, `core`), `direction` (`received`, `sent`) | [Signalling messages](<https://docs.ellanetworks.com/mocn/reference/api/signalling_messages/index.md>) recorded. |
| `ellamocn_signalling_messages_dropped_total` | Counter |  | Signalling messages not recorded because recording fell behind. |
| `ellamocn_traffic_history_dropped_bytes_total` | Counter | `reason` (`ledger_full`, `timeout`, `shutdown`, `invalid_key`) | Bytes of traffic that could not be added to the [traffic history](<https://docs.ellanetworks.com/mocn/reference/api/traffic/index.md>). |
| `ellamocn_ue_connections` | Gauge | `interface`, `operator` | UE connections relayed, by operator. |
| `ellamocn_api_request_duration_seconds` | Histogram | `method`, `route`, `code` | Duration of API requests. |
| `ellamocn_oidc_logins_total` | Counter | `outcome` (`success`, or a [login error](<https://docs.ellanetworks.com/mocn/reference/api/auth/index.md#errors>)) | Logins through the identity provider, by outcome. |
| `ellamocn_database_query_duration_seconds` | Histogram | `pool` (`write`, `read`) | Duration of database queries. |
| `ellamocn_database_query_errors_total` | Counter | `pool` (`write`, `read`) | Failed database queries. |
| `ellamocn_database_storage_bytes` | Gauge | `file` (`main`, `wal`) | Size of the database on disk. |
| `ellamocn_ipsec_tunnel_state` | Gauge | `operator`, `state` (`up`, `connecting`, `down`, `unavailable`) | 1 for the current [state](<https://docs.ellanetworks.com/mocn/reference/api/operators/index.md#ipsec-status>) of the operator's IPsec tunnel, 0 for the others. Only for operators with `ipsec`. |
| `ellamocn_ipsec_connection_attempts_total` | Counter | `operator`, `result` (`success`, or an IPsec [`reason`](<https://docs.ellanetworks.com/mocn/reference/api/operators/index.md#ipsec-status>)) | IPsec connection attempts to the operator's SeGW, by result. |
| `ellamocn_ipsec_peer_certificate_expiry_timestamp_seconds` | Gauge | `operator` | Expiry of the certificate the operator's SeGW authenticated with, in seconds since the Unix epoch. Only while the tunnel is `up` with `certificate`. |
| `ellamocn_ipsec_operator_ca_expiry_timestamp_seconds` | Gauge | `operator` | Earliest expiry in the operator's `ipsec.operator_ca`, in seconds since the Unix epoch. Only with `certificate`. |
| `ellamocn_ipsec_certificate_expiry_timestamp_seconds` | Gauge | `operator` | Earliest expiry in the chain of each operator's [IPsec certificate](<https://docs.ellanetworks.com/mocn/reference/api/operators/index.md#get-the-ipsec-certificate>), in seconds since the Unix epoch. Absent while none is installed. |
| `ellamocn_ipsec_charon_connected` | Gauge |  | 1 while Ella MOCN is connected to charon, 0 otherwise. |
| `ellamocn_encryption_node_locked` | Gauge |  | 1 when Ella MOCN cannot unlock its [encryption keys](<https://docs.ellanetworks.com/mocn/explanation/encryption_at_rest/index.md#locked-state>). |
| `ellamocn_encryption_key_available` | Gauge |  | 1 when Ella MOCN can use its configured encryption key. Checked every minute. |
| `ellamocn_encryption_undecryptable_reads_total` | Counter |  | Reads of secrets that cannot be decrypted. The secret is left out. |
| `ellamocn_build_info` | Gauge | `version`, `revision`, `branch`, `goversion`, `goos`, `goarch`, `tags` | Build information. Always 1. |
| `go_*` | Gauge, Counter, Summary |  | Go runtime. |
| `process_*` | Gauge, Counter |  | Process memory, CPU and file descriptors. |

### User-plane metrics

With [user-plane aggregation](<https://docs.ellanetworks.com/mocn/explanation/user_plane_aggregation_with_ebpf/index.md>):

| Metric | Type | Labels | Description |
| --- | --- | --- | --- |
| `ellamocn_user_plane_enabled` | Gauge |  | 1 when `ran.user_plane.enabled` is `true` in the [configuration file](<https://docs.ellanetworks.com/mocn/reference/config_file/index.md>), 0 otherwise. |
| `ellamocn_user_plane_datapath_loaded` | Gauge |  | 1 while the user-plane eBPF program is loaded, 0 otherwise. |
| `ellamocn_user_plane_state` | Gauge | `operator`, `state` (`ready`, `unavailable`, `off`) | 1 for the operator's current [user-plane state](<https://docs.ellanetworks.com/mocn/reference/api/operators/index.md>), 0 for the other states. |
| `ellamocn_user_plane_unavailable` | Gauge | `operator`, `reason` (`not_connected`, `no_route`, `route_mismatch`, `no_address`, `interface_error`, `too_many_operators`) | 1 for the [reason](<https://docs.ellanetworks.com/mocn/reference/api/operators/index.md>) while the state is `unavailable`, 0 otherwise. |
| `ellamocn_user_plane_tunnels` | Gauge | `operator`, `direction` | GTP-U tunnels relayed. |
| `ellamocn_user_plane_tunnel_setups_total` | Counter | `operator`, `direction` | GTP-U tunnels set up. |
| `ellamocn_user_plane_tunnel_setup_failures_total` | Counter | `operator`, `interface` (`s1`, `ng`), `procedure`, `reason` (`user_plane_unavailable`, `no_route`, `route_mismatch`, `no_address`, `no_teid`, `too_many_paths`, `invalid_address`, `unknown_endpoint`, `other`) | E-RABs, PDU sessions and procedures whose user-plane transport could not be relayed. |
| `ellamocn_user_plane_packets_total` | Counter | `operator`, `radio`, `direction` | Packets relayed, not counting handover forwarding. |
| `ellamocn_user_plane_bytes_total` | Counter | `operator`, `radio`, `direction` | Bytes relayed, not counting handover forwarding. |
| `ellamocn_user_plane_dropped_packets_total` | Counter | `operator`, `path` (`fast`, `slow`), `reason` | GTP-U messages dropped. |
| `ellamocn_user_plane_slow_path_packets_total` | Counter | `reason` | Packets on user-plane interfaces that the fast path left to the kernel. |
| `ellamocn_user_plane_slow_path_relayed_total` | Counter | `operator`, `direction` | G-PDUs, End Markers and Tunnel Status messages relayed by the slow path. |
| `ellamocn_user_plane_error_indications_total` | Counter | `origin`, `result` | GTP-U Error Indications. |
| `ellamocn_user_plane_peer_up` | Gauge | `operator`, `side` (`radio`, `core`), `peer` | 0 once 3 Echo Requests in a row, sent every 60 s, go unanswered, 3 to 4 minutes after the peer stops answering. 1 otherwise. Present while a tunnel of the operator relays to the peer. |
| `ellamocn_user_plane_bpf_map_entries` | Gauge | `map` (`tunnels`, `tunnel_stats`, `ifaces`, `path_stats`) | Entries in a map of the user-plane datapath. |
| `ellamocn_user_plane_bpf_map_max_entries` | Gauge | `map` (`tunnels`, `tunnel_stats`, `ifaces`, `path_stats`) | Capacity of a map of the user-plane datapath. |
| `ellamocn_user_plane_bpf_map_memory_bytes` | Gauge | `map` (`tunnels`, `tunnel_stats`, `ifaces`, `config`, `path_stats`, `drops`, `passes`) | Kernel memory locked by a map of the user-plane datapath. |

## Traces

Ella MOCN exports [OpenTelemetry](<https://opentelemetry.io/>) traces when `telemetry.enabled` is set in the [configuration file](<https://docs.ellanetworks.com/mocn/reference/config_file/index.md>).

| Property | Value |
| --- | --- |
| Export | OTLP over gRPC, without TLS |
| Service | `ella-mocn` |
| Propagation | W3C Trace Context |

### Spans

| Span | Kind | Description |
| --- | --- | --- |
| `{method} {route}` | Server | A request to the API. |
| `s1ap/receive` | Server, Consumer | An S1AP message from a radio or an MME. |
| `s1ap/send` | Client, Producer | An S1AP message to a radio or an MME. |
| `ngap/receive` | Server, Consumer | An NGAP message from a radio or an AMF. |
| `ngap/send` | Client, Producer | An NGAP message to a radio or an AMF. |
| `db.{call}`, such as `db.CreateUser` | Internal | A database call within a trace. |

### RAN trace correlation

When an MME or AMF activates a trace for a UE, that UE's S1AP and NGAP spans join the core's trace.

## Profiles

Ella MOCN exposes the [net/http/pprof](<https://pkg.go.dev/net/http/pprof>) API at [`/api/v1/pprof/`](<https://docs.ellanetworks.com/mocn/reference/api/pprof/index.md>).

## Dashboards

Ella MOCN ships with a [Grafana](<https://grafana.com/>) dashboard. Import its JSON file from the repository.

### Overview

This dashboard uses Prometheus metrics to show the health of Ella MOCN on one screen: service status, radios and UE connections by operator, and performance.

[![Overview Dashboard](<https://docs.ellanetworks.com/mocn/images/dashboard_overview.png>)](<https://docs.ellanetworks.com/mocn/images/dashboard_overview.png>)

Grafana dashboard for Overview.

- Data Sources: Prometheus
- Dashboard JSON: [observability/grafana/dashboards/overview.json](<https://github.com/ellanetworks/mocn/blob/main/observability/grafana/dashboards/overview.json>)

To import it, open **Dashboards \> New \> Import** in Grafana and upload the JSON file.
