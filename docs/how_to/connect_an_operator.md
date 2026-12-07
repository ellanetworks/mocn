---
description: Step-by-step instructions to connect Ella MOCN to an operator's MMEs and AMFs.
---

# Connect an Operator

This guide connects Ella MOCN to an operator's core, through its MMEs for 4G, its AMFs for 5G, or both.

1. In **Operators**, click **Create**, then enter the operator's name and PLMNs.
2. If the operator's core is reached through its security gateway, [connect over IPsec](#connect-over-ipsec).
3. [Connect the operator's MME](#connect-the-operators-mme), [the operator's AMF](#connect-the-operators-amf), or both.
4. [Connect a radio](connect_a_radio.md) that broadcasts one of the operator's PLMNs.

## Connect over IPsec

Get from the operator:

- The address and IKE identity (SeGW ID) of its security gateway (SeGW).
- Ella MOCN's addresses inside the tunnel (inner addresses).
- Its networks that hold its MMEs, AMFs, S-GWs and UPFs.
- Its CA certificate, or a pre-shared key.

### Run charon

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

### Turn On IPsec

1. Open the operator. In **IPsec**, on the **Tunnel** panel, click **Edit**.
2. Under **Authentication**, choose **Certificate**.
3. Enter the **SeGW address** and the **SeGW ID**.
4. Paste the operator's CA certificate into **Operator CA**.
5. Enter the **Inner addresses** and the **Operator networks**.
6. Click **Save**.

The tunnel's status is **Down** until a certificate is installed.

### Install a Certificate

To have the operator's CA sign a certificate for Ella MOCN:

1. On the **Certificate** panel, click **Actions**, then **Generate CSR**.
2. Enter the **Subject** and the names the operator expects, then click **Generate**.
3. In the **Pending CSR** dialog, click **Download**, and send the CSR to the operator.
4. When the operator returns the signed certificate, click **Actions**, then **Install Signed Certificate**.
5. Paste the certificate, followed by any intermediate CA certificates, into **Certificate chain**, then click **Install**.

To use a certificate and private key you already have instead, click **Actions**, then **Import Certificate**, paste the **Certificate chain** and the **Private key**, and click **Import**.

### Check the Tunnel

On the **Tunnel** panel, check that the status is **Up**. Hover over the status to see the reason it is not.

The addresses of the operator's MMEs and AMFs must be in the operator networks.

### Use a Pre-shared Key

1. On the **Tunnel** panel, click **Edit**.
2. Under **Authentication**, choose **Pre-shared key**.
3. Enter the key the operator gave you in **Pre-shared key**, or click **Generate** and send the key to the operator.
4. If another operator with a pre-shared key uses the same SeGW ID, give each of the two operators its own **Local ID**.
5. Click **Save**.

### Renew the Certificate

1. On the **Certificate** panel, click **Actions**, then **Generate CSR**. The current subject and names are filled in.
2. Click **Generate**, and send the CSR to the operator.
3. When the operator returns the signed certificate, click **Actions**, then **Install Signed Certificate**, paste the chain and click **Install**.

The current certificate stays in use until the new one is installed.

## Connect the Operator's MME

1. Open the operator. In **Overview**, click **Edit**. Under **4G Gateway Identity**, turn on **Set a Global eNB ID**, enter the Global eNB ID the operator assigned to you and click **Save**.
2. In **Core Network Nodes**, click **Add Core Node**, choose **MME (4G)**, enter the MME's addresses and click **Add**.
3. Ask the operator to accept your Global eNB ID, the TAIs of your 4G radios and the name `Ella MOCN` on its MMEs.
4. Once a 4G radio is connected, check that the MME's status is **Up**.

## Connect the Operator's AMF

1. Open the operator. In **Overview**, click **Edit**. Under **5G Gateway Identity**, turn on **Set a Global gNB ID**, enter the Global gNB ID the operator assigned to you and click **Save**.
2. In **Core Network Nodes**, click **Add Core Node**, choose **AMF (5G)**, enter the AMF's addresses and click **Add**.
3. Ask the operator to accept your Global gNB ID, the TAIs of your 5G radios and the name `Ella MOCN` on its AMFs.
4. Once a 5G radio is connected, check that the AMF's status is **Up**.

To carry the operator's subscriber traffic through Ella MOCN, [enable user-plane aggregation](enable_user_plane_aggregation.md).
