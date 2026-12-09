---
description: How Ella MOCN can carry subscriber traffic between the radios and each operator, and when to use it.
---

# User-Plane Aggregation with eBPF

While signalling always goes through Ella MOCN, you can choose to have subscriber traffic go through Ella MOCN too. This is called user-plane aggregation.

## Direct vs aggregated

<figure markdown="span">
  ![User-plane aggregation](../images/user_plane_aggregation.svg){ width="800" }
  <figcaption>User-plane aggregation</figcaption>
</figure>

### Direct

Each radio sends its traffic straight to the operator's network. The radios and the operator's network must reach each other, so every radio needs an address the operator can route to.

### Aggregated

Ella MOCN carries the traffic between the radios and the operator's network. The operator sees only Ella MOCN's address, and the radios stay on the neutral host's private network. Subscriber traffic follows the same path as Ella MOCN's signalling to that operator, typically its IPsec tunnel.

#### How Ella MOCN forwards traffic

Ella MOCN uses eBPF [Traffic Control](https://docs.ebpf.io/linux/program-type/BPF_PROG_TYPE_SCHED_CLS/) to relay subscriber traffic between the radios and the operators' networks in the kernel. It puts its own tunnel endpoints in place of the radios' and the operators', so each side only ever sees Ella MOCN. It never touches the traffic inside the tunnels.

Ella MOCN only measures traffic for operators with user-plane aggregation.

## More information

- [How to Enable User-Plane Aggregation](../how_to/enable_user_plane_aggregation.md).
- [How to Connect an Operator](../how_to/connect_an_operator.md).
