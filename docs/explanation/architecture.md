---
description: Where Ella MOCN sits between a neutral host's radios and the operators' cores, and what each side sees.
---

# Architecture

Ella MOCN is a Multi-Operator Core Network (MOCN) gateway. It lets one neutral host radio network serve the subscribers of several mobile operators, with each operator keeping its own core network.

<figure markdown="span">
  ![Neutral host architecture](../images/architecture.svg){ width="800" }
  <figcaption>Neutral host architecture</figcaption>
</figure>

## Each side only sees Ella MOCN

- **Radios** connect to Ella MOCN as if it were their core. They broadcast the networks of every operator they serve, and need no per-operator configuration.
- **Each operator** sees Ella MOCN as a single base station. The operator provisions one node, however large the neutral host's network grows.

Adding an operator does not touch the radios, and adding a radio does not involve the operators.

When a phone connects, it picks one of the networks the radio broadcasts, and Ella MOCN sends its signalling to the operator that owns that network.

## IPsec to operators

Ella MOCN integrates with operator cores over IPsec tunnels. It keeps one tunnel per operator, to that operator's security gateway (SeGW).

Ella MOCN includes [charon](https://docs.strongswan.org/docs/latest/daemons/charon.html), strongSwan's IKE daemon. For each operator, Ella MOCN gives charon the operator's settings, and charon authenticates with the operator's SeGW and sets up the encrypted tunnel. Ella MOCN then sends its traffic for that operator through the tunnel: signalling to the MMEs and AMFs, and subscriber traffic with [user-plane aggregation](user_plane_aggregation_with_ebpf.md).

Ella MOCN and the SeGW authenticate each other in one of two ways, chosen per operator:

- **Certificates (default)**: Ella MOCN and each operator's SeGW prove who they are with certificates. Each operator gives Ella MOCN its CA certificate, and its CA signs a certificate for Ella MOCN.
- **Pre-shared Keys**: Both sides know the same secret. It is simpler to set up, but anyone who learns the key can impersonate Ella MOCN, and both sides must change it together.

## Mobility

When a phone moves between radios, the operator's core stays in charge of the handover, as it would with its own radios. Ella MOCN delivers the handover to the right radio, so phones keep their connection as they move through the neutral host's network. The core finds Ella MOCN by tracking area, so the neutral host's tracking areas must not be reused elsewhere in the operator's network.

## Public warnings

The sharing operators agree on one of them to send public warnings, such as emergency alerts, for the whole shared network. Ella MOCN broadcasts that operator's warnings on every radio in the warning area, and does not broadcast warnings from the others. When a radio restarts, Ella MOCN tells that operator, so its warnings are sent to the radio again.
