---
description: Reference of the configuration file of Ella MOCN.
---

# Configuration File

Ella MOCN is configured using a YAML file. Start Ella MOCN with the `--config` flag to specify its path. Unknown keys are rejected. Changes take effect on restart.

The operators and radios are not in this file: they are in the database, and set with the UI or the [API](api/index.md).

## Parameters

- `logging` (object, optional): The logging configuration.
    - `level` (string, optional): The log level: `debug`, `info`, `warn`, or `error`. Default `info`.
- `db` (object): The database configuration.
    - `path` (string): The path to the SQLite database file. The [signalling messages](api/signalling_messages.md) are in `signalling_messages.db`, in the same directory.
- `api` (object, optional): The HTTP API and UI.
    - `address` (string, optional): The IP address to listen on. Default `0.0.0.0`.
    - `port` (int, optional): The TCP port to listen on. Default `5030`.
    - `tls` (object, optional): Serve over HTTPS, TLS 1.2 or later. Default: plain HTTP.
        - `cert` (string): The path to the PEM certificate chain, the server's certificate first.
        - `key` (string): The path to the PEM private key.
- `ran` (object, optional): The radios.
    - `signalling` (object, optional): The S1 and NG listeners that radios connect to.
        - `address` (string, optional): The IP address to listen on. Default `0.0.0.0`.
        - `s1_port` (int, optional): The SCTP port of S1. Default `36412`.
        - `ng_port` (int, optional): The SCTP port of NG. Default `38412`.
    - `user_plane` (object, optional): The user plane towards the radios.
        - `enabled` (boolean, optional): Allow [user-plane aggregation](../explanation/user_plane_aggregation_with_ebpf.md). Needs the capabilities in the [system requirements](system_reqs.md). Default `false`.
        - `name` (string): The network interface that radios' user traffic arrives on. Either `name` or `address` must be set when `enabled` is `true`, not both.
        - `address` (string): Ella MOCN's user-plane address towards the radios. Either `name` or `address` must be set when `enabled` is `true`, not both.
- `encryption` (object, optional): [Encryption at rest](../explanation/encryption_at_rest.md).
    - `key` (object, optional): The encryption key. Default: a key file next to the database.
        - `type` (string, optional): `file` or `pkcs11`. Default `file`.
        - `file` (object, optional): With `type: file`.
            - `path` (string, optional): The path to the key file: one line of base64, of at least 32 bytes. Created when absent. Default `encryption.key` in the database's directory.
        - `pkcs11` (object): With `type: pkcs11`. The key is on an HSM.
            - `library` (string): The absolute path to the HSM's PKCS#11 library.
            - `token_label` (string): The label of the token. Either `token_label` or `slot` must be set.
            - `slot` (int): The slot number. Either `token_label` or `slot` must be set.
            - `pin_file` (string): The path to a file holding the user PIN.
            - `key_label` (string): The label of the key.
            - `mechanism` (string): `aes-gcm`, for an AES-256 key with a check value, or `rsa-oaep`, for an RSA key of 3072 bits or more, with SHA-256. See the [validated HSMs](system_reqs.md#hsms).
    - `previous_key` (object, optional): The key being replaced, while [changing the encryption key](../how_to/change_the_encryption_key.md), or the key of a backup to restore. Same fields as `key`.
- `telemetry` (object, optional): The [traces](observability.md#traces).
    - `enabled` (boolean, optional): Export traces. Default `false`.
    - `otlp_endpoint` (string): The `host:port` of an OTLP/gRPC collector, over plain gRPC. Required when `enabled` is `true`.

With the snap, the configuration file is `/var/snap/ella-mocn/common/mocn.yaml`.

## Example

```yaml
logging:
  level: info
db:
  path: /var/lib/mocn/mocn.db
api:
  address: 0.0.0.0
  port: 5030
  tls:
    cert: /etc/mocn/api.pem
    key: /etc/mocn/api.key
ran:
  signalling:
    address: 0.0.0.0
    s1_port: 36412
    ng_port: 38412
  user_plane:
    enabled: true
    name: eth1
telemetry:
  enabled: true
  otlp_endpoint: localhost:4317
```
