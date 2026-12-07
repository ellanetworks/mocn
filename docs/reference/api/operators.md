---
description: RESTful API reference for managing the operators that share Ella MOCN.
---

# Operators

An operator is a core network that shares the radios through Ella MOCN: its PLMNs, the Global eNB ID and Global gNB ID with which Ella MOCN presents itself to its core, and its MMEs and AMFs.

## List Operators

This path returns the operators, sorted by name, with the state of their MMEs and AMFs.

| Method | Path                |
| ------ | ------------------- |
| GET    | `/api/v1/operators` |

### Response Fields

| Field                       | Type    | Description |
| --------------------------- | ------- | ----------- |
| `name`                      | string  | Name. |
| `pws_operator`              | boolean | Whether the operator's core connects the common CBC, whose warnings (PWS) are broadcast to every cell. |
| `plmns`                     | array   | PLMNs, each with `mcc` and `mnc`. |
| `global_enb_id`             | object  | Global eNB ID that Ella MOCN uses towards the operator's MMEs. Absent when unset. |
| `global_enb_id.plmn`        | object  | PLMN, with `mcc` and `mnc`. |
| `global_enb_id.enb_id_type` | string  | `macro`, `short_macro` or `long_macro`. |
| `global_enb_id.enb_id`      | int     | eNB ID. |
| `global_gnb_id`             | object  | Global gNB ID that Ella MOCN uses towards the operator's AMFs. Absent when unset. |
| `global_gnb_id.plmn`        | object  | PLMN, with `mcc` and `mnc`. |
| `global_gnb_id.gnb_id`      | int     | gNB ID. |
| `global_gnb_id.bit_length`  | int     | gNB ID length, in bits. |
| `mmes`                      | array   | MMEs. Empty when none. |
| `mmes[].tnl_addresses`      | array   | Addresses of the MME, reached over one SCTP association to port 36412. |
| `mmes[].status`             | object  | State of the MME. See [MME Status](#mme-status). |
| `amfs`                      | array   | AMFs. Empty when none. |
| `amfs[].tnl_addresses`      | array   | Addresses of the AMF, reached over one SCTP association to port 38412. |
| `amfs[].status`             | object  | State of the AMF. See [AMF Status](#amf-status). |
| `user_plane.aggregation`    | boolean | Whether user traffic goes through Ella MOCN ([user-plane aggregation](../../explanation/user_plane_aggregation_with_ebpf.md)). Always `false` when `ran.user_plane.enabled` is `false` in the configuration file. |
| `user_plane.status`         | object  | State of the operator's user plane. See [User-Plane Status](#user-plane-status). |
| `ipsec`                     | object  | IPsec tunnel to the operator's security gateway (SeGW). Absent when the operator is not reached over IPsec. |
| `ipsec.segw.address`        | string  | The SeGW's IP address or FQDN. |
| `ipsec.segw.id`             | string  | The SeGW's IKE identity. Absent when it defaults to `ipsec.segw.address`. |
| `ipsec.local_id`            | string  | Ella MOCN's IKE identity. Absent when it is the default. |
| `ipsec.auth`                | string  | `certificate` or `psk`. |
| `ipsec.operator_ca`         | string  | PEM certificates Ella MOCN trusts for the SeGW. Only with `certificate`. |
| `ipsec.psk_set`             | boolean | `true` when a pre-shared key is stored. The pre-shared key is never returned. |
| `ipsec.inner_addresses`     | array   | Ella MOCN's addresses inside the tunnel, IPv4 first. |
| `ipsec.operator_networks`   | array   | The operator's networks reached through the tunnel. |
| `ipsec.certificate`         | object  | The certificate Ella MOCN authenticates with to the SeGW: `origin`, `subject`, `sans`, `not_after` and `warnings`, as in [Get the IPsec Certificate](#get-the-ipsec-certificate). Absent when none is installed. |
| `ipsec.csr`                 | object  | The pending CSR: `subject` and `sans`. Absent when none is pending. |
| `ipsec.status`              | object  | State of the tunnel. See [IPsec Status](#ipsec-status). Absent until Ella MOCN first handles the tunnel. |
| `ue_connections`            | int     | UE-associated logical S1-connections and NG-connections across the operator's MMEs and AMFs. |

### Sample Response

```json
{
    "result": {
        "items": [
            {
                "name": "Operator A",
                "pws_operator": true,
                "plmns": [{"mcc": "001", "mnc": "01"}],
                "global_enb_id": {
                    "plmn": {"mcc": "001", "mnc": "01"},
                    "enb_id_type": "macro",
                    "enb_id": 1
                },
                "global_gnb_id": {
                    "plmn": {"mcc": "001", "mnc": "01"},
                    "gnb_id": 1,
                    "bit_length": 22
                },
                "mmes": [
                    {
                        "tnl_addresses": ["127.0.0.2"],
                        "status": {
                            "state": "up",
                            "since": "2026-11-13T16:31:55.645317884Z",
                            "primary_tnl_address": "127.0.0.2",
                            "mme_name": "mme-a",
                            "served_gummeis": [
                                {
                                    "served_plmns": [{"mcc": "001", "mnc": "01"}],
                                    "served_group_ids": [1],
                                    "served_mmecs": [1]
                                }
                            ],
                            "relative_mme_capacity": 255,
                            "overload": [
                                {
                                    "gummei": {
                                        "plmn": {"mcc": "001", "mnc": "01"},
                                        "mme_group_id": 1,
                                        "mme_code": 1
                                    },
                                    "overload_action": "reject_non_emergency_mo_dt",
                                    "traffic_load_reduction_indication": 50
                                }
                            ],
                            "ue_connections": 2
                        }
                    }
                ],
                "amfs": [{"tnl_addresses": ["10.0.1.5"]}],
                "ue_connections": 2
            },
            {
                "name": "Operator B",
                "pws_operator": false,
                "plmns": [{"mcc": "001", "mnc": "02"}],
                "global_enb_id": {
                    "plmn": {"mcc": "001", "mnc": "02"},
                    "enb_id_type": "macro",
                    "enb_id": 2
                },
                "mmes": [
                    {
                        "tnl_addresses": ["127.0.0.3"],
                        "status": {
                            "state": "up",
                            "since": "2026-11-13T16:31:55.645358627Z",
                            "primary_tnl_address": "127.0.0.3",
                            "mme_name": "mme-b",
                            "served_gummeis": [
                                {
                                    "served_plmns": [{"mcc": "001", "mnc": "02"}],
                                    "served_group_ids": [2],
                                    "served_mmecs": [1]
                                }
                            ],
                            "relative_mme_capacity": 255,
                            "ue_connections": 2
                        }
                    }
                ],
                "amfs": [],
                "ue_connections": 2
            }
        ]
    }
}
```

### MME Status

The state of an MME, learned from its S1 association and not stored.

| Field                   | Type   | Description |
| ----------------------- | ------ | ----------- |
| `state`                 | string | `disconnected`: no SCTP association. `connected`: SCTP association up, S1 Setup not completed. `up`: S1 Setup succeeded. `setup_failed`: the MME answered S1 SETUP FAILURE. |
| `since`                 | string | When the MME entered its current state. |
| `primary_tnl_address`   | string | The MME address the SCTP association sends to. Absent without an association. |
| `mme_name`              | string | MME Name from the S1 SETUP RESPONSE or MME CONFIGURATION UPDATE. Absent when the MME sent none. |
| `served_gummeis`        | array  | Served GUMMEIs from the S1 SETUP RESPONSE or MME CONFIGURATION UPDATE. Absent before the S1 Setup. |
| `served_gummeis[].served_plmns`     | array | Served PLMNs, each with `mcc` and `mnc`. |
| `served_gummeis[].served_group_ids` | array | Served MME group IDs, `0` to `65535`. |
| `served_gummeis[].served_mmecs`     | array | Served MME codes, `0` to `255`. |
| `relative_mme_capacity` | int    | Relative MME Capacity, `0` to `255`. Absent before the S1 Setup. |
| `overload`              | array  | The GUMMEIs of the MME with an ongoing overload action, from OVERLOAD START and OVERLOAD STOP. Only GUMMEIs of the operator's PLMNs are kept and relayed. Absent when none. Cleared when the S1 association is lost. |
| `overload[].gummei`     | object | GUMMEI: `plmn`, `mme_group_id` (`0` to `65535`) and `mme_code` (`0` to `255`). |
| `overload[].overload_action` | string | Overload Action from the last OVERLOAD START that applies to the GUMMEI: `reject_non_emergency_mo_dt`, `reject_rrc_cr_signalling`, `permit_emergency_sessions_and_mobile_terminated_services_only`, `permit_high_priority_sessions_and_mobile_terminated_services_only`, `reject_delay_tolerant_access`, `permit_high_priority_sessions_and_exception_reporting_and_mobile_terminated_services_only` or `not_accept_mo_data_or_delay_tolerant_access_from_cp_ciot`. |
| `overload[].traffic_load_reduction_indication` | int | Traffic Load Reduction Indication from the same OVERLOAD START: the percentage of the traffic to reject, `1` to `99`. Absent when the MME did not include it. |
| `ue_connections`        | int    | UE-associated logical S1-connections relayed to the MME. |

### User-Plane Status

The state of the operator's user plane, derived from the host's routes and not stored.

| Field        | Type   | Description |
| ------------ | ------ | ----------- |
| `state`      | string | `ready`: Ella MOCN relays the operator's new sessions. `unavailable`: user-plane aggregation is on, but Ella MOCN refuses the operator's new sessions; UEs still register. `off`: user-plane aggregation is off for the operator. |
| `reason`     | string | Why the user plane is unavailable. Absent otherwise. `not_connected`: no association with the operator's MMEs or AMFs. `no_route`: no route to an MME or AMF. `route_mismatch`: the route to an MME or AMF no longer leaves by the interface its association uses, or two of them use different interfaces or addresses. `no_address`: the route to an MME or AMF no longer has the association's address as its source. `interface_error`: Ella MOCN cannot attach to the interface. `too_many_operators`: more operators use user-plane aggregation than Ella MOCN supports. |
| `interface`  | string | The interface the host routes the operator's MMEs and AMFs through. Absent without an association. |
| `addresses`  | array  | Ella MOCN's addresses toward the operator, at most one IPv4 and one IPv6: the source addresses of its associations with the operator's MMEs and AMFs. |
| `since`      | string | When the user plane entered its current state. |

### IPsec Status

The state of the operator's IPsec tunnel, learned from charon and not stored.

| Field                          | Type   | Description |
| ------------------------------ | ------ | ----------- |
| `state`                        | string | `up`: the IKE SA and one Child SA per operator network are established. `connecting`: Ella MOCN is connecting to the SeGW. `down`: the last attempt failed; Ella MOCN tries again with backoff, up to every 2 minutes. `unavailable`: charon is not reachable. |
| `segw_address`                 | string | The SeGW address of the tunnel or of the last attempt. Absent before the first attempt. |
| `since`                        | string | When the tunnel entered its current state. |
| `reason`                       | string | Class of `error`. `no_answer`: the SeGW did not answer. `resolve_failed`: `segw.address` did not resolve. `auth_failed`: authentication failed, on either side. `certificate_invalid`: a certificate is not trusted, is revoked, has no CRL distribution point, or does not meet the profile. `certificate_missing`: `auth` is `certificate` and no certificate is installed. `proposal_rejected`: no common algorithms or traffic selectors. `config_invalid`: the settings cannot be applied on the host. `other`: any other error. Absent when `error` is absent and while `unavailable`. |
| `error`                        | string | The last failure, as charon reports it, kept while `connecting` and `down`. `charon is not reachable` while `unavailable`. Absent while `up`. |
| `peer_certificate.subject`     | string | Subject of the certificate the SeGW authenticated with. Only with `certificate` while `up`. |
| `peer_certificate.not_after`   | string | Its expiry. |

### AMF Status

The state of an AMF, learned from its NG association and not stored.

| Field                   | Type   | Description |
| ----------------------- | ------ | ----------- |
| `state`                 | string | `disconnected`: no SCTP association. `connected`: SCTP association up, NG Setup not completed. `up`: NG Setup succeeded. `setup_failed`: the AMF answered NG SETUP FAILURE. |
| `since`                 | string | When the AMF entered its current state. |
| `primary_tnl_address`   | string | The AMF address the SCTP association sends to. Absent without an association. |
| `amf_name`              | string | AMF Name from the NG SETUP RESPONSE or AMF CONFIGURATION UPDATE. Absent before the NG Setup. |
| `served_guamis`         | array  | Served GUAMI List from the NG SETUP RESPONSE or AMF CONFIGURATION UPDATE, each with `plmn`, `amf_region_id` (`0` to `255`), `amf_set_id` (`0` to `1023`) and `amf_pointer` (`0` to `63`). Absent before the NG Setup. |
| `plmn_support`          | array  | PLMN Support List from the NG SETUP RESPONSE or AMF CONFIGURATION UPDATE. Absent before the NG Setup. |
| `plmn_support[].plmn`   | object | PLMN, with `mcc` and `mnc`. |
| `plmn_support[].snssais` | array | S-NSSAIs, each with `sst` (`0` to `255`) and `sd` (6 hex digits, absent when none). |
| `relative_amf_capacity` | int    | Relative AMF Capacity, `0` to `255`. Absent before the NG Setup. |
| `unavailable_guamis`    | array  | GUAMIs that an AMF STATUS INDICATION marked unavailable, in the format of `served_guamis`. Absent when none. Cleared by NG Setup and by an AMF CONFIGURATION UPDATE with a Served GUAMI List. |
| `overload`              | array  | The ongoing overload actions of the AMF, from OVERLOAD START and OVERLOAD STOP. A GUAMI is in at most one item: a later OVERLOAD START replaces the earlier one for its GUAMIs. Absent when none. Cleared by NG Setup and the loss of the NG association. |
| `overload[].guamis`     | array  | The GUAMIs of the operator's PLMNs in the GUAMI List of the OVERLOAD START, in the format of `served_guamis`. The served GUAMIs of the operator's PLMNs when the OVERLOAD START has no GUAMI List. |
| `overload[].overload_action` | string | Overload Action of the AMF Overload Response: `reject_non_emergency_mo_dt`, `reject_rrc_cr_signalling`, `permit_emergency_sessions_and_mobile_terminated_services_only` or `permit_high_priority_sessions_and_mobile_terminated_services_only`. Absent when the AMF did not include it. |
| `overload[].traffic_load_reduction_indication` | int | AMF Traffic Load Reduction Indication: the percentage of the traffic to reject, `1` to `99`. Absent when the AMF did not include it. |
| `overload[].slices`     | array  | Overload Start NSSAI List: each with `snssais`, and `overload_action` (Slice Overload Response) and `traffic_load_reduction_indication` (Slice Traffic Load Reduction Indication) when the AMF included them. Absent when none. |
| `ue_connections`        | int    | UE-associated logical NG-connections relayed to the AMF. |

## Get an Operator

This path returns an operator, with the state of its MMEs and AMFs and its UE connections by radio.

| Method | Path                       |
| ------ | -------------------------- |
| GET    | `/api/v1/operators/{name}` |

### Path Parameters

| Name   | Type   | Description |
| ------ | ------ | ----------- |
| `name` | string | Operator name. |

### Response Fields

The fields of [List Operators](#list-operators), plus:

| Field                                      | Type   | Description |
| ------------------------------------------ | ------ | ----------- |
| `ue_connections_by_radio`                  | array  | UE-associated logical S1-connections and NG-connections of the operator, by radio. Lists every radio that broadcasts one of the operator's PLMNs, and every other radio with UE connections of the operator, sorted by name, or by `ref` for a radio without a name. |
| `ue_connections_by_radio[].ref`            | string | The radio's [`ref`](radios.md#list-radios). |
| `ue_connections_by_radio[].type`           | string | The radio's `type`: `eNB` or `gNB`. |
| `ue_connections_by_radio[].global_enb_id`  | object | The radio's `global_enb_id`. Absent when the radio has none. |
| `ue_connections_by_radio[].global_gnb_id`  | object | The radio's `global_gnb_id`. Absent when the radio has none. |
| `ue_connections_by_radio[].name`           | string | The radio's `name`. Absent when the radio sent none. |
| `ue_connections_by_radio[].ue_connections` | int    | UE-associated logical S1-connections or NG-connections. |

### Sample Response

```json
{
    "result": {
        "name": "Operator B",
        "pws_operator": false,
        "plmns": [{"mcc": "001", "mnc": "02"}],
        "global_enb_id": {
            "plmn": {"mcc": "001", "mnc": "02"},
            "enb_id_type": "macro",
            "enb_id": 2
        },
        "mmes": [
            {
                "tnl_addresses": ["127.0.0.3"],
                "status": {
                    "state": "up",
                    "since": "2026-11-13T16:31:55.645358627Z",
                    "primary_tnl_address": "127.0.0.3",
                    "mme_name": "mme-b",
                    "served_gummeis": [
                        {
                            "served_plmns": [{"mcc": "001", "mnc": "02"}],
                            "served_group_ids": [2],
                            "served_mmecs": [1]
                        }
                    ],
                    "relative_mme_capacity": 255,
                    "ue_connections": 2
                }
            }
        ],
        "amfs": [],
        "ue_connections": 2,
        "ue_connections_by_radio": [
            {
                "ref": "eNB:001-01:MacroeNB-0019b",
                "type": "eNB",
                "global_enb_id": {
                    "plmn": {"mcc": "001", "mnc": "01"},
                    "enb_id_type": "macro",
                    "enb_id": 411
                },
                "name": "enb-north",
                "ue_connections": 1
            },
            {
                "ref": "eNB:001-01:MacroeNB-0019c",
                "type": "eNB",
                "global_enb_id": {
                    "plmn": {"mcc": "001", "mnc": "01"},
                    "enb_id_type": "macro",
                    "enb_id": 412
                },
                "name": "enb-south",
                "ue_connections": 1
            }
        ]
    }
}
```

## Create an Operator

This path returns the operator as [Get an Operator](#get-an-operator) returns it.

| Method | Path                |
| ------ | ------------------- |
| POST   | `/api/v1/operators` |

### Request Body

| Field                         | Type    | Required | Description |
| ----------------------------- | ------- | -------- | ----------- |
| `name`                        | string  | Yes      | 1 to 64 characters, after leading and trailing spaces are removed. Unique. |
| `pws_operator`                | boolean | No       | Default `false`. At most one operator has `true`. Only an Admin can set it to `true`, or change it on an update. |
| `plmns`                       | array   | Yes      | 1 to 12 PLMNs, each listed once, and owned by no other operator. Operators with MMEs have at most 32 PLMNs in total, and operators with AMFs at most 12. |
| `plmns[].mcc`                 | string  | Yes      | 3 digits. |
| `plmns[].mnc`                 | string  | Yes      | 2 or 3 digits. |
| `global_enb_id`               | object  | No       | Absent for none. Required with `mmes`. |
| `global_enb_id.plmn`          | object  | Yes      | One of `plmns`. |
| `global_enb_id.enb_id_type`   | string  | Yes      | `macro`, `short_macro` or `long_macro`. |
| `global_enb_id.enb_id`        | int     | Yes      | `0` to `1048575` for `macro`, `262143` for `short_macro`, `2097151` for `long_macro`. |
| `global_gnb_id`               | object  | No       | Absent for none. Required with `amfs`. |
| `global_gnb_id.plmn`          | object  | Yes      | One of `plmns`. |
| `global_gnb_id.gnb_id`        | int     | Yes      | `0` to 2^`bit_length` - 1. |
| `global_gnb_id.bit_length`    | int     | Yes      | `22` to `32`. |
| `mmes`                        | array   | No       | MMEs. |
| `mmes[].tnl_addresses`        | array   | Yes      | At least one IPv4 or IPv6 unicast address, without a zone, that is not unspecified, link-local or the IPv4 broadcast address. An address appears at most once across the operator's MMEs. Returned in canonical form. |
| `amfs`                        | array   | No       | AMFs. |
| `amfs[].tnl_addresses`        | array   | Yes      | At least one IPv4 or IPv6 unicast address, without a zone, that is not unspecified, link-local or the IPv4 broadcast address. An address appears at most once across the operator's AMFs. Returned in canonical form. |
| `user_plane`                  | object  | No       | Absent for the defaults. |
| `user_plane.aggregation`      | boolean | No       | Default `true` when `ran.user_plane.enabled` is `true` in the configuration file, `false` otherwise. `true` gets `400` when it is `false`. |
| `ipsec`                       | object  | No       | Absent for no IPsec. |
| `ipsec.segw`                  | object  | Yes      | The operator's SeGW. |
| `ipsec.segw.address`          | string  | Yes      | IP address, or FQDN resolved again at each connection attempt; each resolved address is tried in turn. An IP address is in none of the `ipsec.operator_networks` of any operator. |
| `ipsec.segw.id`               | string  | With `certificate` | The SeGW's IKE identity: an FQDN, an IP address, or a DN with `CN`, `O`, `OU`, `C`, `ST`, `L` and `DC`, up to 255 characters. The SeGW's certificate must carry it. Default with `psk`: `ipsec.segw.address`. |
| `ipsec.local_id`              | string  | No       | Ella MOCN's IKE identity, in the same forms as `ipsec.segw.id`. Default with `certificate`: the first DNS name or IP address in the installed certificate's subjectAltName, or its subject when it has none. Default with `psk`: Ella MOCN's outer address. With `certificate`, the installed certificate, if any, must carry it. With `psk`, operators that share an `ipsec.segw.id` each set a different one. |
| `ipsec.auth`                  | string  | Yes      | `certificate` or `psk`. |
| `ipsec.operator_ca`           | string  | With `certificate` | PEM: the CA certificates that sign the SeGW's certificate, or the SeGW's self-signed certificate. Each is valid, version 3, signed with SHA-256 or stronger, with an RSA key of at least 2048 bits or an EC key of at least 256 bits. A CA certificate has basicConstraints CA and keyCertSign. |
| `ipsec.psk`                   | string  | With `psk`, unless a key is stored | 16 to 256 characters. Absent or empty keeps the stored key. |
| `ipsec.inner_addresses`       | array   | Yes      | One IPv4 address, one IPv6 address, or one of each, as agreed with the operator. Unicast, not unspecified, link-local or the IPv4 broadcast address. Used by no other operator, and in no other operator's `ipsec.operator_networks`. |
| `ipsec.operator_networks`     | array   | Yes      | 1 to 16 networks, as CIDR prefixes without host bits set or as addresses for a single host, not `0.0.0.0/0` or `::/0`, each with an inner address of its IP version. They do not overlap each other, nor another operator's `ipsec.operator_networks`, `ipsec.inner_addresses` or IP `ipsec.segw.address`. Every address in `mmes` and `amfs` is in one of them. |

The read-only fields of the responses, `mmes[].status`, `amfs[].status`, `user_plane.status`, `ipsec.status`, `ipsec.psk_set`, `ipsec.certificate`, `ipsec.csr`, `ue_connections` and `ue_connections_by_radio`, are ignored. Other unknown fields get `400`.

### Sample Request

```json
{
    "name": "Operator A",
    "pws_operator": true,
    "plmns": [{"mcc": "001", "mnc": "01"}],
    "global_enb_id": {"plmn": {"mcc": "001", "mnc": "01"}, "enb_id_type": "macro", "enb_id": 1},
    "global_gnb_id": {"plmn": {"mcc": "001", "mnc": "01"}, "gnb_id": 1, "bit_length": 22},
    "mmes": [{"tnl_addresses": ["127.0.0.2"]}],
    "amfs": [{"tnl_addresses": ["10.0.1.5"]}]
}
```

### Sample Response

```json
{
    "result": {
        "name": "Operator A",
        "pws_operator": true,
        "plmns": [{"mcc": "001", "mnc": "01"}],
        "global_enb_id": {
            "plmn": {"mcc": "001", "mnc": "01"},
            "enb_id_type": "macro",
            "enb_id": 1
        },
        "global_gnb_id": {
            "plmn": {"mcc": "001", "mnc": "01"},
            "gnb_id": 1,
            "bit_length": 22
        },
        "mmes": [
            {
                "tnl_addresses": ["127.0.0.2"],
                "status": {
                    "state": "disconnected",
                    "since": "2026-11-13T16:31:55.645317884Z",
                    "ue_connections": 0
                }
            }
        ],
        "amfs": [
            {
                "tnl_addresses": ["10.0.1.5"],
                "status": {
                    "state": "disconnected",
                    "since": "2026-11-13T16:31:55.645320112Z",
                    "ue_connections": 0
                }
            }
        ],
        "ue_connections": 0,
        "ue_connections_by_radio": [
            {
                "ref": "eNB:001-01:MacroeNB-0019b",
                "type": "eNB",
                "global_enb_id": {
                    "plmn": {"mcc": "001", "mnc": "01"},
                    "enb_id_type": "macro",
                    "enb_id": 411
                },
                "name": "enb-north",
                "ue_connections": 0
            },
            {
                "ref": "eNB:001-01:MacroeNB-0019c",
                "type": "eNB",
                "global_enb_id": {
                    "plmn": {"mcc": "001", "mnc": "01"},
                    "enb_id_type": "macro",
                    "enb_id": 412
                },
                "name": "enb-south",
                "ue_connections": 0
            },
            {
                "ref": "gNB:001-01:000001@22",
                "type": "gNB",
                "global_gnb_id": {
                    "plmn": {"mcc": "001", "mnc": "01"},
                    "gnb_id": 1,
                    "bit_length": 22
                },
                "name": "gnb-east",
                "ue_connections": 0
            }
        ]
    }
}
```

## Update an Operator

This path replaces the whole operator. A different `name` renames it. An absent `ipsec` removes the operator's IPsec. It takes the request body of [Create an Operator](#create-an-operator), and returns the operator the same way.

| Method | Path                       |
| ------ | -------------------------- |
| PUT    | `/api/v1/operators/{name}` |

### Sample Request

```json
{
    "name": "Operator D",
    "plmns": [{"mcc": "001", "mnc": "04"}]
}
```

### Sample Response

```json
{
    "result": {
        "name": "Operator D",
        "pws_operator": false,
        "plmns": [{"mcc": "001", "mnc": "04"}],
        "mmes": [],
        "amfs": [],
        "ue_connections": 0,
        "ue_connections_by_radio": []
    }
}
```

## Delete an Operator

| Method | Path                       |
| ------ | -------------------------- |
| DELETE | `/api/v1/operators/{name}` |

### Sample Response

```json
{
    "result": {
        "message": "Operator deleted successfully"
    }
}
```

## Reset an Operator's IPsec Tunnel

Closes the operator's IPsec tunnel and connects again, resolving `ipsec.segw.address` again. It gets `409` when the operator has no `ipsec` or its tunnel is not set up yet, and `503` when charon is not reachable or Ella MOCN is busy.

| Method | Path                                     |
| ------ | ---------------------------------------- |
| POST   | `/api/v1/operators/{name}/ipsec/reset`   |

### Sample Response

```json
{
    "result": {
        "message": "IPsec tunnel reset"
    }
}
```

## Get the IPsec Certificate

Returns the certificate Ella MOCN authenticates with to the operator's SeGW. It gets `404` with `No certificate` when none is installed. The private key is never returned.

| Method | Path                                         |
| ------ | -------------------------------------------- |
| GET    | `/api/v1/operators/{name}/ipsec/certificate` |

### Response Fields

| Field       | Type   | Description |
| ----------- | ------ | ----------- |
| `origin`    | string | `imported`, with its private key, or `generated` by Ella MOCN from a CSR. |
| `subject`   | string | Subject of the certificate. |
| `sans`      | array  | DNS names and IP addresses in the certificate's subjectAltName. |
| `not_after` | string | Expiry time. |
| `warnings`  | array  | Where the certificate departs from the recommendations of the SEG certificate profile of TS 33.310 clauses 6.1.1 and 6.1.3: no DNS name or IP address in the subjectAltName, an extended key usage without `ipsecIKE`, or a short RSA key. Empty when none. |
| `chain`     | string | Certificate chain in PEM, the certificate first. |

### Sample Response

```json
{
    "result": {
        "origin": "generated",
        "subject": "CN=mocn.neutralhost.example,O=Neutral Host",
        "sans": ["mocn.neutralhost.example"],
        "not_after": "2027-12-01T00:00:00Z",
        "warnings": [],
        "chain": "-----BEGIN CERTIFICATE-----\n...\n-----END CERTIFICATE-----\n"
    }
}
```

## Install the IPsec Certificate

Installs the certificate Ella MOCN authenticates with to the operator's SeGW, and returns it as [Get the IPsec Certificate](#get-the-ipsec-certificate) does. An operator whose tunnel is `up` reauthenticates with the new certificate.

| Method | Path                                         |
| ------ | -------------------------------------------- |
| PUT    | `/api/v1/operators/{name}/ipsec/certificate` |

### Request Body

| Field               | Type   | Required | Description |
| ------------------- | ------ | -------- | ----------- |
| `certificate_chain` | string | Yes      | PEM, 1 to 8 certificates, the certificate first and each signed by the next. |
| `private_key`       | string | No       | Unencrypted PEM key: PKCS#8, PKCS#1 or SEC 1. RSA of at least 2048 bits with a public exponent of at least 65537, ECDSA of at least 256 bits, or Ed25519. Never returned. |

| `private_key` | Certificate's key                   | Result |
| ------------- | ----------------------------------- | ------ |
| Present       | `private_key`                       | Replaces the installed certificate. `origin` is `imported`. |
| Absent        | The pending CSR's key               | Replaces the installed certificate and removes the CSR. `origin` is `generated`. |
| Absent        | The installed certificate's key     | Replaces the installed certificate's chain. `origin` is unchanged. |
| Absent        | Another key                         | `400`: `The certificate does not match the pending CSR or the installed certificate`. |

It gets `400` when the certificate does not match the key, when a certificate is signed with SHA-1, MD5 or MD2, when a key is weaker than `private_key` allows, when a certificate is expired or not yet valid, when the chain is not in order, when the certificate's key usage is not critical or allows neither `digitalSignature` nor `nonRepudiation`, when it has no subjectAltName or no CRL distribution point, or when the certificate does not carry `ipsec.local_id`.

## Generate an IPsec CSR

Generates an ECDSA P-256 key and a CSR that requests a critical digitalSignature key usage, and replaces any pending CSR. The installed certificate stays in use until a certificate for the CSR is installed. Returns `201`.

| Method | Path                                 |
| ------ | ------------------------------------ |
| POST   | `/api/v1/operators/{name}/ipsec/csr` |

### Request Body

| Field     | Type   | Required | Description |
| --------- | ------ | -------- | ----------- |
| `subject` | string | Yes      | RFC 4514 DN with `CN`, `O`, `OU`, `C`, `ST`, `L` and `DC`, such as `CN=mocn.neutralhost.example,O=Neutral Host`. It has `CN`, and `O` or `DC`. `C` is 2 upper-case letters. `DC` is a DNS label. |
| `sans`    | array  | Yes      | 1 to 16 DNS names or IP addresses. |

### Response Fields

| Field     | Type   | Description |
| --------- | ------ | ----------- |
| `subject` | string | Subject of the CSR. |
| `sans`    | array  | DNS names and IP addresses in the CSR's subjectAltName. |
| `csr`     | string | CSR in PEM. |

### Sample Request

```json
{
    "subject": "CN=mocn.neutralhost.example,O=Neutral Host",
    "sans": ["mocn.neutralhost.example"]
}
```

## Get the IPsec CSR

Returns the pending CSR, with the fields of [Generate an IPsec CSR](#generate-an-ipsec-csr). It gets `404` with `No pending CSR` when none is pending.

| Method | Path                                 |
| ------ | ------------------------------------ |
| GET    | `/api/v1/operators/{name}/ipsec/csr` |

## Delete the IPsec CSR

Deletes the pending CSR and its key. It gets `404` when none is pending.

| Method | Path                                 |
| ------ | ------------------------------------ |
| DELETE | `/api/v1/operators/{name}/ipsec/csr` |

### Sample Response

```json
{
    "result": {
        "message": "CSR deleted"
    }
}
```
