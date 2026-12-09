---
description: System requirements for running Ella MOCN.
---

# System Requirements

Ella MOCN runs on any Linux distribution, on amd64 and arm64.

|  | Up to 10,000 subscribers | Up to 100,000 subscribers |
|------------|-------------|-------------|
| **Operating System** | Linux, kernel 6.6 or later with SCTP | Linux, kernel 6.6 or later with SCTP |
| **CPU** | 2 cores, amd64 or arm64 | 4 cores, amd64 or arm64 |
| **Memory** | 1 GB RAM | 2 GB RAM |
| **Disk** | 50 GB | 500 GB |
| **Capabilities** | `CAP_NET_ADMIN` and `CAP_NET_BIND_SERVICE`, plus `CAP_BPF`, `CAP_PERFMON` and `CAP_NET_RAW` with user-plane aggregation | `CAP_NET_ADMIN` and `CAP_NET_BIND_SERVICE`, plus `CAP_BPF`, `CAP_PERFMON` and `CAP_NET_RAW` with user-plane aggregation |

## Kubernetes

Ella MOCN should work on most Kubernetes distributions. It has been validated on **GKE**, **OpenShift**, **RKE2**, and **kind**.

| Requirement | Value |
|-------------|-------|
| **Nodes** | Meet the host requirements above |
| **Kubernetes** | 1.30 or later, with SCTP Services |
| **RAN network** | Radios reach Ella MOCN's S1 and NG ports, either through an SCTP `LoadBalancer` or `NodePort` Service, or at the pod's address on a [Multus](https://github.com/k8snetworkplumbingwg/multus-cni) network. On a Multus network, the Helm chart uses the `macvlan` and `static` [CNI plugins](https://github.com/containernetworking/plugins). |
| **User-plane aggregation** | A Multus network, with the `tuning` CNI plugin allowed to set `net.ipv4.ip_forward` and `net.ipv6.conf.all.forwarding` |
| **Pod Security** | `privileged` |
| **Capabilities** | `NET_ADMIN` and `NET_BIND_SERVICE`, plus `BPF`, `PERFMON` and `NET_RAW` with user-plane aggregation |
| **Storage** | A default StorageClass with `ReadWriteOnce` volumes |

## HSMs

Ella MOCN should work with most PKCS#11 HSMs. It has been validated on:

| HSM | Mode | Mechanisms |
|-----|------|------------|
| **AWS CloudHSM** | FIPS | `aes-gcm`, `rsa-oaep` |
| **Google Cloud HSM** | — | `rsa-oaep` |
| **Thales Luna Cloud HSM** | FIPS | `aes-gcm`, `rsa-oaep` |
| **YubiHSM 2** | — | `rsa-oaep` |
| **SoftHSM** | — | `aes-gcm` |
