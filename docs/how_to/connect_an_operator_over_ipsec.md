---
description: Step-by-step instructions to reach an operator's core through an IPsec tunnel to its security gateway.
---

# Connect an Operator over IPsec

This guide connects Ella MOCN to an operator's security gateway (SeGW) through an IPsec tunnel. Ella MOCN then reaches the operator's MMEs and AMFs through the tunnel.

Get from the operator:

- The SeGW's address and its IKE identity (SeGW ID).
- Ella MOCN's addresses inside the tunnel (inner addresses).
- The operator's networks that hold its MMEs, AMFs, S-GWs and UPFs.
- The operator's CA certificate, or a pre-shared key.

## 1. Run charon

=== "Snap"

    ```shell
    sudo snap connect ella-mocn:network-control
    sudo snap start --enable ella-mocn.charon
    ```

=== "Docker"

    In `docker-compose.yaml`, add `NET_ADMIN` and the `charon-run` volume to the `ella-mocn` service, and add a `charon` service:

    ```yaml
    services:
      ella-mocn:
        cap_add: [NET_ADMIN]
        volumes:
          - ella-mocn-data:/data
          - charon-run:/run/charon
      charon:
        image: ghcr.io/ellanetworks/ella-mocn:latest
        entrypoint: /usr/lib/ipsec/charon
        restart: unless-stopped
        network_mode: host
        cap_add: [NET_ADMIN, NET_BIND_SERVICE]
        volumes:
          - charon-run:/run/charon

    volumes:
      charon-run:
    ```

    ```shell
    docker compose up -d
    ```

=== "Kubernetes"

    In `values.yaml`, set:

    ```yaml
    ipsec:
      enabled: true
    ```

    ```shell
    helm upgrade ella-mocn oci://ghcr.io/ellanetworks/charts/ella-mocn --version <version> --namespace ella -f values.yaml
    ```

    The namespace must allow the `privileged` Pod Security level.

## 2. Turn On IPsec

1. Open the operator. In **IPsec**, on the **Tunnel** panel, click **Edit**.
2. Under **Authentication**, choose **Certificate**.
3. Enter the **SeGW address** and the **SeGW ID**.
4. Paste the operator's CA certificate into **Operator CA**.
5. Enter the **Inner addresses** and the **Operator networks**.
6. Click **Save**.

The tunnel's status is **Down** until a certificate is installed.

## 3. Install a Certificate

To have the operator's CA sign a certificate for Ella MOCN:

1. On the **Certificate** panel, click **Actions**, then **Generate CSR**.
2. Enter the **Subject** and the names the operator expects, then click **Generate**.
3. In the **Pending CSR** dialog, click **Download**, and send the CSR to the operator.
4. When the operator returns the signed certificate, click **Actions**, then **Install Signed Certificate**.
5. Paste the certificate, followed by any intermediate CA certificates, into **Certificate chain**, then click **Install**.

To use a certificate and private key you already have instead, click **Actions**, then **Import Certificate**, paste the **Certificate chain** and the **Private key**, and click **Import**.

## 4. Check the Tunnel

On the **Tunnel** panel, check that the status is **Up**. Hover over the status to see the reason it is not.

Then [connect the operator's MMEs and AMFs](connect_an_operator.md). Their addresses must be in the operator networks.

## Use a Pre-shared Key

1. On the **Tunnel** panel, click **Edit**.
2. Under **Authentication**, choose **Pre-shared key**.
3. Enter the key the operator gave you in **Pre-shared key**, or click **Generate** and send the key to the operator.
4. If another operator with a pre-shared key uses the same SeGW ID, give each of the two operators its own **Local ID**.
5. Click **Save**.

## Renew the Certificate

1. On the **Certificate** panel, click **Actions**, then **Generate CSR**. The current subject and names are filled in.
2. Click **Generate**, and send the CSR to the operator.
3. When the operator returns the signed certificate, click **Actions**, then **Install Signed Certificate**, paste the chain and click **Install**.

The current certificate stays in use until the new one is installed.
