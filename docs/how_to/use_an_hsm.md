---
description: Step-by-step instructions to keep the encryption key of Ella MOCN on a hardware security module.
---

# Use an HSM

Keep the [encryption key](../explanation/encryption_at_rest.md) on a hardware security module (HSM), so that it never leaves the device. Here we use a YubiHSM 2. See the [validated HSMs](../reference/system_reqs.md#hsms).

## Prerequisites

- A Linux host, with the HSM's PKCS#11 library installed.
- Ella MOCN installed from the binary or from source, as in [Install](install.md).

## 1. Store the HSM PIN

Store the HSM's PIN in a file that Ella MOCN can read:

```shell
echo -n '0001password' | sudo install -D -m 0600 /dev/stdin /etc/ella-mocn/hsm.pin
```

Replace `0001password` with your PIN.

## 2. Configure Ella MOCN to use the HSM

Add the `encryption` block to Ella MOCN's configuration file:

```yaml
encryption:
  key:
    type: pkcs11
    pkcs11:
      library: /usr/lib/x86_64-linux-gnu/pkcs11/yubihsm_pkcs11.so
      token_label: YubiHSM
      pin_file: /etc/ella-mocn/hsm.pin
      key_label: ella-mocn
      mechanism: rsa-oaep
```

If Ella MOCN already ran with a key file, follow [Change the Encryption Key](change_the_encryption_key.md) instead.

## 3. Configure the HSM's library

Configure the library as its vendor documents. For a YubiHSM 2 on USB:

```shell
echo "connector = yhusb://" | sudo tee /etc/ella-mocn/yubihsm_pkcs11.conf
```

Start Ella MOCN with `YUBIHSM_PKCS11_CONF=/etc/ella-mocn/yubihsm_pkcs11.conf` in its environment.

## 4. Verify

Ella MOCN's logs name the HSM key, such as `ella-mocn/eb17800de3a5eb9f`, and `GET /api/v1/status` returns `"encryption_key": "pkcs11"`.
