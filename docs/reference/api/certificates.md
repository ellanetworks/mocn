---
description: RESTful API reference for the certificates Ella MOCN authenticates with to the operators' security gateways.
---

# Certificates

A certificate is a certificate chain and its private key, which Ella MOCN uses to authenticate to an operator's security gateway (SeGW) over IPsec. An operator uses one through [`ipsec.certificate`](operators.md#create-an-operator). The private key is never returned.

## List Certificates

This path returns the certificates, sorted by name, without their chain and CSR.

| Method | Path                   |
| ------ | ---------------------- |
| GET    | `/api/v1/certificates` |

### Query Parameters

| Name       | In    | Type | Default | Allowed | Description |
| ---------- | ----- | ---- | ------- | ------- | ----------- |
| `page`     | query | int  | `1`     | `>= 1`  | 1-based page index. |
| `per_page` | query | int  | `25`    | `1…100` | Number of items per page. |

### Response Fields

`items` holds the certificates of the page, `page` and `per_page` echo the query, and `total_count` is the number of certificates. Each certificate has:

| Field         | Type    | Description |
| ------------- | ------- | ----------- |
| `name`        | string  | Name. |
| `origin`      | string  | `imported`, with its private key, or `generated` by Ella MOCN. |
| `subject`     | string  | Subject of the certificate, or of the CSR while it is pending. |
| `sans`        | array   | DNS names and IP addresses in the subjectAltName of the certificate, or of the CSR while it is pending. |
| `not_after`   | string  | Expiry time. `null` while the CSR is pending. |
| `csr_pending` | boolean | Whether the CSR still waits for its signed chain. |
| `warnings`    | array   | Where the certificate departs from the SEG certificate profile of TS 33.310 clauses 6.1.1 and 6.1.3. Empty when none. |
| `operators`   | array   | Names of the operators that use the certificate. |

### Sample Response

```json
{
    "result": {
        "items": [
            {
                "name": "neutral-host",
                "origin": "generated",
                "subject": "CN=mocn.neutralhost.example,O=Neutral Host",
                "sans": ["mocn.neutralhost.example"],
                "not_after": "2027-12-01T00:00:00Z",
                "csr_pending": false,
                "warnings": [],
                "operators": ["Operator A"]
            }
        ],
        "page": 1,
        "per_page": 25,
        "total_count": 1
    }
}
```

## Get a Certificate

| Method | Path                          |
| ------ | ----------------------------- |
| GET    | `/api/v1/certificates/{name}` |

### Path Parameters

| Name   | Type   | Description |
| ------ | ------ | ----------- |
| `name` | string | Certificate name, URL-encoded. |

### Response Fields

The fields of a certificate in [List Certificates](#list-certificates), and:

| Field   | Type   | Description |
| ------- | ------ | ----------- |
| `chain` | string | Certificate chain in PEM, the certificate first. Absent while the CSR is pending. |
| `csr`   | string | CSR in PEM. Only for `generated`. |

## Create a Certificate

This path imports a certificate chain and its private key, or generates a private key and a CSR. It returns the certificate as [Get a Certificate](#get-a-certificate) returns it.

| Method | Path                   |
| ------ | ---------------------- |
| POST   | `/api/v1/certificates` |

### Request Body

Either `certificate_chain` and `private_key`, or `subject` and `sans`.

| Field               | Type   | Required | Description |
| ------------------- | ------ | -------- | ----------- |
| `name`              | string | Yes      | 1 to 64 characters, after leading and trailing spaces are removed. Unique: a name in use gets `409`. |
| `certificate_chain` | string | To import | PEM, 1 to 8 certificates, the certificate first and each signed by the next. |
| `private_key`       | string | To import | Unencrypted PEM key: PKCS#8, PKCS#1 or SEC 1. RSA of at least 2048 bits with a public exponent of at least 65537, ECDSA of at least 256 bits, or Ed25519. |
| `subject`           | string | To generate | RFC 4514 DN with `CN`, `O`, `OU`, `C`, `ST`, `L` and `DC`, such as `CN=mocn.neutralhost.example,O=Neutral Host`. It has `CN`, and `O` or `DC`. `C` is 2 upper-case letters. `DC` is a DNS label. |
| `sans`              | array  | To generate | 1 to 16 DNS names or IP addresses. |

A generated certificate has an ECDSA P-256 key and a CSR that requests a critical digitalSignature key usage.

An imported chain gets `400` when the certificate does not match the key, when a certificate is signed with SHA-1, MD5 or MD2, when a key is weaker than `private_key` allows, when a certificate is expired or not yet valid, or when the chain is not in order.

### Sample Request

```json
{
    "name": "neutral-host",
    "subject": "CN=mocn.neutralhost.example,O=Neutral Host",
    "sans": ["mocn.neutralhost.example"]
}
```

## Upload a Certificate Chain

This path stores the signed chain for a CSR, or a renewed chain for the same key, with the checks of [Create a Certificate](#create-a-certificate). It returns the certificate as [Get a Certificate](#get-a-certificate) returns it.

| Method | Path                                |
| ------ | ----------------------------------- |
| PUT    | `/api/v1/certificates/{name}/chain` |

### Request Body

| Field               | Type   | Required | Description |
| ------------------- | ------ | -------- | ----------- |
| `certificate_chain` | string | Yes      | PEM, 1 to 8 certificates, the certificate first and each signed by the next. |

Operators whose tunnel is `up` with this certificate reauthenticate with the new chain.

## Delete a Certificate

This path deletes the certificate and its private key. It gets `409` while an operator uses the certificate.

| Method | Path                          |
| ------ | ----------------------------- |
| DELETE | `/api/v1/certificates/{name}` |

### Sample Response

```json
{
    "result": {
        "message": "Certificate deleted"
    }
}
```
