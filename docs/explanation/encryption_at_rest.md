---
description: What Ella MOCN encrypts on disk, where its encryption key lives, and what that protects against.
---

# Encryption at Rest

Ella MOCN encrypts its secrets before writing them to disk.

## What is encrypted

- IPsec pre-shared keys and private keys
- The key that signs logins, and the single sign-on secrets

## The encryption key

One key protects all secrets. It lives in one of two places:

- **A key file.** Ella MOCN creates it next to the database. On Kubernetes, it comes from a Secret that the chart generates, or that you create.
- **An HSM.** The key never leaves the device. See [Use an HSM](../how_to/use_an_hsm.md).

## Backups

Secrets in a backup are encrypted, and the backup never holds the key. Without the key, a backup cannot be restored: keep a copy of it, apart from the backups. See [Back Up and Restore](../how_to/back_up_and_restore.md).

## Locked state

When Ella MOCN cannot use the key at startup, because its HSM is unplugged or its key file is wrong, it is locked. It keeps relaying S1 and NG, but refuses logins, and cannot bring up IPsec tunnels. It unlocks on its own once the key is back.

A running Ella MOCN keeps its keys in memory: a key file or HSM that is briefly unavailable does not stop it.

## Rotating and changing the key

Ella MOCN encrypts secrets with data keys that it creates and stores in its database, locked by the encryption key.

- [Rotating](../reference/api/encryption.md) replaces the data keys. The encryption key stays the same. Older secrets are re-encrypted in the background, then the old data keys are deleted.
- [Changing the key](../how_to/change_the_encryption_key.md) replaces the encryption key, for example after a host is compromised or to move it to an HSM. It takes one restart, and also rotates the data keys.
