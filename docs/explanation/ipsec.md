---
description: How Ella MOCN reaches operators' cores through IPsec tunnels, and why it works the way it does.
---

# IPsec to Operators

## Why a Tunnel

A neutral host often reaches an operator's core over a network the operator does not control, such as the internet. Operators protect their cores behind a security gateway (SeGW), and only accept traffic that arrives through an encrypted tunnel to it.

## How It Works

Ella MOCN keeps one IPsec tunnel per operator, to that operator's SeGW. Inside the tunnel, Ella MOCN uses addresses the operator gives it, and the tunnel reaches the operator's networks: its MMEs and AMFs, and, with [user-plane aggregation](user_plane_aggregation_with_ebpf.md), its S-GWs and UPFs.

Ella MOCN manages the tunnels itself. You enter each operator's settings, and Ella MOCN brings the tunnel up, routes the operator's networks through it, retries when the SeGW does not answer, and shows the tunnel's state. Ella MOCN includes charon, strongSwan's IKE daemon, and runs it itself for the key exchange. There is nothing to install, start or configure: IPsec is ready as soon as Ella MOCN runs, and each operator uses it or not.

## Certificates

With certificates, each side proves who it is with a certificate signed by a CA the other side trusts. The operator gives Ella MOCN its CA certificate, so that Ella MOCN can check the SeGW's certificate. In turn, the operator's CA signs a certificate for Ella MOCN.

Each operator has its own certificate, because each operator trusts only its own CA. To get one, Ella MOCN generates a key and a certificate signing request (CSR). The operator's CA signs the CSR, and the private key never leaves Ella MOCN. A certificate you already have can also be imported, with its key.

Renewing works the same way. Ella MOCN generates a new CSR while the current certificate stays in use, and switches to the new certificate once it is installed, without bringing the tunnel down.

Ella MOCN refuses a certificate that operators' SeGWs would reject, such as one without a revocation list address. It shows a warning when a certificate is accepted but weaker than recommended.

## Pre-shared Keys

A pre-shared key is a secret that both sides know. It is simpler to set up than certificates, but a leaked key lets anyone impersonate Ella MOCN, and changing it needs both sides at once. Ella MOCN supports pre-shared keys for operators that use them, and uses certificates by default.
