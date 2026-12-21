---
description: Reference for performance results - datapath throughput, CPU, latency and memory with user-plane aggregation, and signalling rate, latency and memory.
---

# Performance

This reference document contains performance test results of Ella MOCN's datapath with [user-plane aggregation](../explanation/user_plane_aggregation_with_ebpf.md), and of its signalling.

On a 96-vCPU virtual machine, Ella MOCN relays 230 Gbps of subscriber traffic at 0% loss, and adds about 0.1 ms of one-way latency. On a 20-core host, it relays 17,000 4G attaches or 11,000 5G registrations per second with user-plane aggregation.

## Datapath

### Throughput by packet size

The following table outlines Ella MOCN's uplink throughput at 0% loss for different packet sizes:

| Packet size (B) | Throughput (Mpps) | Throughput (Gbps) |
| --------------- | ----------------- | ----------------- |
| 64              | 19.8              | 10.1              |
| 512             | 19.8              | 80.9              |
| 1456            | 19.8              | 230               |

/// table-caption | <
Uplink throughput at 0% loss by packet size
///

The packet size is the subscriber IP packet, without Ethernet and GTP-U encapsulation.

### Throughput by direction

The following table outlines Ella MOCN's throughput at 0% loss for uplink, downlink, and both directions at once, with 1456-byte packets:

| Direction       | Throughput (Gbps) | Throughput (Mpps) |
| --------------- | ----------------- | ----------------- |
| Uplink          | 230               | 19.8              |
| Downlink        | 230               | 19.8              |
| Both directions | 230 (115 + 115)   | 19.8 (9.9 + 9.9)  |

/// table-caption | <
Throughput at 0% loss by direction
///

All packets through Ella MOCN were relayed by the eBPF fast path.

### CPU

The following table outlines the CPU used on the Ella MOCN host, with traffic in both directions and 1456-byte packets:

| Throughput (Gbps) | CPU (vCPUs) |
| ----------------- | ----------- |
| 184               | 23.6        |
| 230               | 27.6        |

/// table-caption | <
CPU on the Ella MOCN host
///

The CPU is the busy time of all vCPUs of the host, wall time minus idle time from `/proc/stat`, averaged over the trial.

### Latency

The following table outlines the one-way user-plane latency, through Ella MOCN and direct, with traffic in both directions and 1456-byte packets:

| Path              | Throughput (Gbps) | Average (µs) | p99 (µs) | Max (µs) |
| ----------------- | ----------------- | ------------ | -------- | -------- |
| Direct            | —                 | 24           | 20       | 82       |
| Through Ella MOCN | 2.5               | 133          | 200      | 380      |
| Through Ella MOCN | 46                | 101          | 200      | 444      |
| Through Ella MOCN | 92                | 90           | 200      | 332      |
| Through Ella MOCN | 139               | 86           | 100      | 299      |
| Through Ella MOCN | 185               | 94           | 100      | 341      |
| Through Ella MOCN | 231               | 106          | 200      | 385      |

/// table-caption | <
One-way user-plane latency
///

The value is the time from a radio's traffic generator, through Ella MOCN, to the operator's S-GW traffic generator. Direct goes from the radio network to the operator network without Ella MOCN.

### Memory

The following table outlines the memory of the user plane by number of sessions, with one E-RAB and two GTP-U tunnels per session, on a host with 16 vCPUs:

| Sessions | Tunnels | eBPF maps (MiB) | Ella MOCN process RSS (MiB) |
| -------- | ------- | --------------- | --------------------------- |
| 0        | 0       | 48.7            | 42.8                        |
| 10,000   | 20,000  | 53.1            | 101.6                       |
| 100,000  | 200,000 | 92.9            | 399.2                       |

/// table-caption | <
User-plane memory
///

| eBPF map       | Fixed          | Per tunnel |
| -------------- | -------------- | ---------- |
| `tunnels`      | 16.0 MiB       | 136 B      |
| `tunnel_stats` | 16.0 MiB       | 96 B       |
| `path_stats`   | 1 MiB per CPU, plus 512 KiB |           |
| Others         | 143 KiB        |            |

/// table-caption | <
eBPF map memory
///

eBPF map memory is kernel memory and is not part of the process RSS.

### Methodology

We performed the throughput, CPU and latency tests on AWS, in one availability zone, with the following virtual machines:

| Component         | Value                                                                    |
| ----------------- | ------------------------------------------------------------------------ |
| Ella MOCN         | `c8gn.24xlarge`: 96 vCPUs, arm64, 300 Gbps, 128 ENA queues per interface |
| OS                | Ubuntu 24.04 LTS                                                         |
| Traffic generator | [TRex](https://trex-tgn.cisco.com) v3.08 on 4 × `c8in.24xlarge`          |
| Fake RAN and core | `mocnperf` on one `c8g.2xlarge`                                          |
| Operators         | 4, each with its own MME and 4 S-GW addresses                            |
| Radios            | 32 eNBs, 8 per operator                                                  |
| Sessions          | 10,000, one E-RAB each                                                   |
| Trial duration    | 10 seconds, 30 seconds for latency                                       |
| Pass criteria     | < 0.01% loss in Ella MOCN, < 0.1% loss before Ella MOCN                  |

/// table-caption | <
Datapath test environment
///

Ella MOCN had `ran.user_plane.enabled` set to `true`, the `forward` chain policy of nftables set to drop, and its NIC interrupts spread over all vCPUs. The radios and the operators were on separate networks, without IPsec.

The memory tests ran on a Google Cloud `n2-standard-16`.

The Terraform plan and test scripts are in [`perf/`](https://github.com/ellanetworks/mocn/tree/main/perf).

## Signalling

### Procedure Rate and Latency

The following table outlines the highest rate of procedures Ella MOCN relayed, with 160 procedures in flight, and the time each took:

| Procedure | User-plane aggregation | Rate (/s) | p50 (ms) | p99 (ms) |
| --------- | ---------------------- | --------- | -------- | -------- |
| 4G attach | Off | 43,981 | 2.27 | 3.74 |
| 4G attach | On  | 17,102 | 6.18 | 9.23 |
| 5G registration | Off | 28,214 | 2.20 | 3.64 |
| 5G registration | On  | 11,763 | 4.06 | 8.63 |
| 5G PDU session establishment | Off | 28,214 | 2.05 | 3.47 |
| 5G PDU session establishment | On  | 11,763 | 6.72 | 10.97 |
| 4G paging | | 87,961 | 1.76 | 3.77 |
| 5G paging | | 103,679 | 1.55 | 3.15 |

/// table-caption | <
Signalling procedure rate and latency
///

The time of a 4G attach or 5G registration runs from the radio's Initial UE Message to the core's Initial Context Setup Request. The time of a PDU session establishment runs from the gNB's Uplink NAS Transport to the AMF's PDU Session Resource Setup Request. The time of a paging runs from the core's Paging to its arrival at every radio in the paging area. In 5G, each UE registers, then establishes one PDU session.

### Memory

The following table outlines the memory of 100,000 connected UEs, with user-plane aggregation:

| Procedure | Connection rate (/s) | Memory per UE |
| --------- | -------------------- | ------------- |
| 4G attach | 20,783 | 4.7 KB |
| 5G registration and PDU session establishment | 12,463 | 5.2 KB |

/// table-caption | <
Signalling memory with 100,000 connected UEs
///

Memory per UE is the process RSS growth from 0 to 100,000 connected UEs, divided by 100,000, and includes the simulated radios and cores. eBPF map memory is in the [datapath memory](#memory).

### Methodology

We performed signalling tests on one host, with the following specifications:

- **CPU**: Intel Core Ultra 7 265K, 20 cores
- **Memory**: 64 GB
- **OS**: Ubuntu, kernel 7.0.0

The tests used the end-to-end benchmarks in `internal/e2ebench` of the Ella MOCN repository: Ella MOCN, simulated eNBs or gNBs, and simulated MMEs or AMFs of two operators ran in one process on the host, over SCTP. Each UE was released after its procedure.

Test parameters:

- **Procedures in flight**: 160, one radio per procedure
- **Paging area**: 8 radios
- **Duration**: 5 seconds per run
- **Runs**: 3, median
- **Memory test**: 100,000 UEs on 100 radios, 256 procedures in flight
