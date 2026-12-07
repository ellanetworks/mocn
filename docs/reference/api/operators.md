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
| `user_plane.aggregation`    | boolean | Whether the operator's user traffic goes through Ella MOCN ([user-plane aggregation](../../explanation/user_plane_aggregation_with_ebpf.md)). `false` when user-plane aggregation is disabled in the configuration file. |
| `user_plane.status`         | object  | State of the operator's user plane. See [User-Plane Status](#user-plane-status). |
| `ipsec`                     | object  | IPsec tunnel to the operator's security gateway (SeGW). Absent when the operator is not reached over IPsec. |
| `ipsec.segw.address`        | string  | The SeGW's IP address or FQDN. |
| `ipsec.segw.id`             | string  | The SeGW's IKE identity. Absent when it defaults to `ipsec.segw.address`. |
| `ipsec.local_id`            | string  | Ella MOCN's IKE identity. Absent when it is the default. |
| `ipsec.auth`                | string  | `certificate` or `psk`. |
| `ipsec.operator_ca`         | string  | The certificates Ella MOCN trusts for the SeGW. Only with `certificate`. |
| `ipsec.psk_set`             | boolean | `true` when a pre-shared key is stored. |
| `ipsec.inner_addresses`     | array   | Ella MOCN's addresses inside the tunnel, IPv4 first. |
| `ipsec.operator_networks`   | array   | The operator's networks reached through the tunnel. |
| `ipsec.certificate`         | object  | The certificate Ella MOCN authenticates with, as in [Get the IPsec Certificate](#get-the-ipsec-certificate). Absent when none is installed. |
| `ipsec.csr`                 | object  | The pending CSR: `subject` and `sans`. Absent when none is pending. |
| `ipsec.status`              | object  | State of the tunnel. See [IPsec Status](#ipsec-status). Absent before the first connection attempt. |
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
| `state`                 | string | `disconnected`, `connected` (S1 Setup not completed), `up` or `setup_failed`. |
| `since`                 | string | When the MME entered its current state. |
| `primary_tnl_address`   | string | The MME address the SCTP association sends to. Absent without an association. |
| `mme_name`              | string | The MME's name. Absent when the MME sent none. |
| `served_gummeis`        | array  | The GUMMEIs the MME serves. Absent before the S1 Setup. |
| `served_gummeis[].served_plmns`     | array | Served PLMNs. |
| `served_gummeis[].served_group_ids` | array | Served MME group IDs. |
| `served_gummeis[].served_mmecs`     | array | Served MME codes. |
| `relative_mme_capacity` | int    | The MME's relative capacity. Absent before the S1 Setup. |
| `overload`              | array  | The MME's ongoing overload actions. Absent when none. |
| `overload[].gummei`     | object | The GUMMEI under overload: `plmn`, `mme_group_id` and `mme_code`. |
| `overload[].overload_action` | string | The overload action, such as `reject_non_emergency_mo_dt`. |
| `overload[].traffic_load_reduction_indication` | int | The percentage of traffic to reject. Absent when the MME sent none. |
| `ue_connections`        | int    | UE-associated logical S1-connections relayed to the MME. |

### User-Plane Status

The state of the operator's user plane, derived from the host's routes and not stored.

| Field        | Type   | Description |
| ------------ | ------ | ----------- |
| `state`      | string | `ready`: Ella MOCN relays the operator's new sessions. `unavailable`: Ella MOCN refuses them. `off`: user-plane aggregation is off for the operator. |
| `reason`     | string | Why the user plane is `unavailable`: `not_connected`, `no_route`, `route_mismatch`, `no_address`, `interface_error` or `too_many_operators`. |
| `interface`  | string | The interface toward the operator's MMEs and AMFs. Absent without an association. |
| `addresses`  | array  | Ella MOCN's addresses toward the operator. |
| `since`      | string | When the user plane entered its current state. |

### IPsec Status

The state of the operator's IPsec tunnel.

| Field                          | Type   | Description |
| ------------------------------ | ------ | ----------- |
| `state`                        | string | `up`: the tunnel is established. `connecting`: Ella MOCN is connecting to the SeGW. `down`: the last attempt failed. `unavailable`: charon is not reachable. |
| `segw_address`                 | string | The SeGW address of the tunnel or of the last attempt. Absent before the first attempt. |
| `since`                        | string | When the tunnel entered its current state. |
| `reason`                       | string | Why the tunnel is down: `no_answer`, `resolve_failed`, `auth_failed`, `certificate_invalid`, `certificate_missing`, `proposal_rejected`, `config_invalid` or `other`. |
| `error`                        | string | The last failure. Absent while `up`. |
| `peer_certificate.subject`     | string | Subject of the certificate the SeGW authenticated with. Only with `certificate` while `up`. |
| `peer_certificate.not_after`   | string | Its expiry. |

### AMF Status

The state of an AMF, learned from its NG association and not stored.

| Field                   | Type   | Description |
| ----------------------- | ------ | ----------- |
| `state`                 | string | `disconnected`, `connected` (NG Setup not completed), `up` or `setup_failed`. |
| `since`                 | string | When the AMF entered its current state. |
| `primary_tnl_address`   | string | The AMF address the SCTP association sends to. Absent without an association. |
| `amf_name`              | string | The AMF's name. Absent before the NG Setup. |
| `served_guamis`         | array  | The GUAMIs the AMF serves, each with `plmn`, `amf_region_id`, `amf_set_id` and `amf_pointer`. Absent before the NG Setup. |
| `plmn_support`          | array  | The PLMNs and slices the AMF supports. Absent before the NG Setup. |
| `plmn_support[].plmn`   | object | PLMN, with `mcc` and `mnc`. |
| `plmn_support[].snssais` | array | S-NSSAIs, each with `sst` and `sd`. |
| `relative_amf_capacity` | int    | The AMF's relative capacity. Absent before the NG Setup. |
| `unavailable_guamis`    | array  | The GUAMIs the AMF reported unavailable. Absent when none. |
| `overload`              | array  | The AMF's ongoing overload actions. Absent when none. |
| `overload[].guamis`     | array  | The GUAMIs under overload. |
| `overload[].overload_action` | string | The overload action, such as `reject_non_emergency_mo_dt`. Absent when the AMF sent none. |
| `overload[].traffic_load_reduction_indication` | int | The percentage of traffic to reject. Absent when the AMF sent none. |
| `overload[].slices`     | array  | Overload actions for specific slices, each with `snssais`, `overload_action` and `traffic_load_reduction_indication`. Absent when none. |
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
| `ue_connections_by_radio`                  | array  | The operator's UE connections, by radio. |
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

Creates an operator, and returns it as [Get an Operator](#get-an-operator) does.

| Method | Path                |
| ------ | ------------------- |
| POST   | `/api/v1/operators` |

### Request Body

| Field                         | Type    | Required | Description |
| ----------------------------- | ------- | -------- | ----------- |
| `name`                        | string  | Yes      | Operator name. |
| `pws_operator`                | boolean | No       | Whether the operator's core connects the common CBC, whose warnings (PWS) are broadcast to every cell. Default `false`. |
| `plmns`                       | array   | Yes      | The operator's PLMNs. |
| `plmns[].mcc`                 | string  | Yes      | MCC. |
| `plmns[].mnc`                 | string  | Yes      | MNC. |
| `global_enb_id`               | object  | With `mmes` | Global eNB ID that Ella MOCN uses towards the operator's MMEs. |
| `global_enb_id.plmn`          | object  | Yes      | PLMN, one of `plmns`. |
| `global_enb_id.enb_id_type`   | string  | Yes      | `macro`, `short_macro` or `long_macro`. |
| `global_enb_id.enb_id`        | int     | Yes      | eNB ID. |
| `global_gnb_id`               | object  | With `amfs` | Global gNB ID that Ella MOCN uses towards the operator's AMFs. |
| `global_gnb_id.plmn`          | object  | Yes      | PLMN, one of `plmns`. |
| `global_gnb_id.gnb_id`        | int     | Yes      | gNB ID. |
| `global_gnb_id.bit_length`    | int     | Yes      | gNB ID length, in bits. |
| `mmes`                        | array   | No       | MMEs. |
| `mmes[].tnl_addresses`        | array   | Yes      | Addresses of the MME. |
| `amfs`                        | array   | No       | AMFs. |
| `amfs[].tnl_addresses`        | array   | Yes      | Addresses of the AMF. |
| `user_plane`                  | object  | No       | User-plane settings. |
| `user_plane.aggregation`      | boolean | No       | Whether the operator's user traffic goes through Ella MOCN. Default `true` when user-plane aggregation is enabled in the configuration file. |
| `ipsec`                       | object  | No       | IPsec tunnel to the operator's SeGW. Absent for none. |
| `ipsec.segw`                  | object  | Yes      | The operator's SeGW. |
| `ipsec.segw.address`          | string  | Yes      | The SeGW's IP address or FQDN. |
| `ipsec.segw.id`               | string  | With `certificate` | The SeGW's IKE identity, carried by its certificate. Default with `psk`: `ipsec.segw.address`. |
| `ipsec.local_id`              | string  | No       | Ella MOCN's IKE identity. Default: from the installed certificate, or Ella MOCN's address with `psk`. |
| `ipsec.auth`                  | string  | Yes      | `certificate` or `psk`. |
| `ipsec.operator_ca`           | string  | With `certificate` | The certificates Ella MOCN trusts for the SeGW, in PEM: its CA certificates, or its self-signed certificate. |
| `ipsec.psk`                   | string  | With `psk`, unless a key is stored | The pre-shared key. Absent keeps the stored key. |
| `ipsec.inner_addresses`       | array   | Yes      | Ella MOCN's addresses inside the tunnel, as agreed with the operator. |
| `ipsec.operator_networks`     | array   | Yes      | The operator's networks reached through the tunnel. They hold the `mmes` and `amfs` addresses. |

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

Replaces an operator. Takes the request body of [Create an Operator](#create-an-operator).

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

Deletes an operator, with its IPsec certificate and pending CSR.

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

Closes and reconnects the operator's IPsec tunnel.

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

Returns the certificate Ella MOCN authenticates with to the operator's SeGW.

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
| `warnings`  | array  | Warnings about the certificate. Empty when none. |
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

Installs the certificate Ella MOCN authenticates with to the operator's SeGW, and returns it as [Get the IPsec Certificate](#get-the-ipsec-certificate) does.

| Method | Path                                         |
| ------ | -------------------------------------------- |
| PUT    | `/api/v1/operators/{name}/ipsec/certificate` |

### Request Body

| Field               | Type   | Required | Description |
| ------------------- | ------ | -------- | ----------- |
| `certificate_chain` | string | Yes      | The certificate, followed by its CA chain, in PEM. |
| `private_key`       | string | No       | The certificate's private key, in PEM. |

| `private_key` | Certificate's key                   | Result |
| ------------- | ----------------------------------- | ------ |
| Present       | `private_key`                       | Replaces the installed certificate. `origin` is `imported`. |
| Absent        | The pending CSR's key               | Replaces the installed certificate and removes the CSR. `origin` is `generated`. |
| Absent        | The installed certificate's key     | Replaces the installed certificate's chain. `origin` is unchanged. |
| Absent        | Another key                         | Refused. |

## Generate an IPsec CSR

Generates an ECDSA P-256 key and a CSR, and replaces any pending CSR.

| Method | Path                                 |
| ------ | ------------------------------------ |
| POST   | `/api/v1/operators/{name}/ipsec/csr` |

### Request Body

| Field     | Type   | Required | Description |
| --------- | ------ | -------- | ----------- |
| `subject` | string | Yes      | The certificate's subject DN, such as `CN=mocn.neutralhost.example,O=Neutral Host`. |
| `sans`    | array  | Yes      | DNS names and IP addresses for the certificate's subjectAltName. |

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

Returns the pending CSR, with the fields of [Generate an IPsec CSR](#generate-an-ipsec-csr).

| Method | Path                                 |
| ------ | ------------------------------------ |
| GET    | `/api/v1/operators/{name}/ipsec/csr` |

## Delete the IPsec CSR

Deletes the pending CSR and its key.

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
