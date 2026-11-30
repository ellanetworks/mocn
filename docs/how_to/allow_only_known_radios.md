---
description: Step-by-step instructions to let only known radios connect to Ella MOCN.
---

# Allow Only Known Radios

This guide lists the radios that may connect to Ella MOCN, then refuses every other radio.

## Prerequisites

- **Ella MOCN**: installed, as in [Install](install.md).
- **Role**: Admin.

## Add the Radios to the Allowlist

1. In **Radios**, open each connected radio whose **Allowlist** column is not **Allowed**, and select **Allow this radio**.
2. Check the PLMNs, the TACs and the addresses, then select **Allow**.
3. For a radio that is not connected, in **Radio Allowlist**, select **Add radio** and enter its Global eNB ID or Global gNB ID, PLMNs, TACs and addresses.

## Turn On the Allowlist

1. In **Radio Allowlist**, next to **Admission: Open**, select **Change**.
2. Select **Allowlist**. Check that no connected radio is listed as about to be disconnected.
3. Confirm.

The header shows **Admission: Allowlist**. A radio that is not on the allowlist is shown in **Radios** with the status **Setup Failed** and the reason.
