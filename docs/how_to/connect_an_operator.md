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

1. Open the operator. On the **Tunnel** panel, click **Edit**, choose **Certificate**, enter the SeGW address, SeGW ID, operator CA, inner addresses and operator networks the operator gave you, and click **Save**.
2. On the **Certificate** panel, click **Actions**, then **Generate CSR**. Enter the subject and names, click **Generate**, then **Download**, and send the CSR to the operator.
3. When the operator returns the signed certificate, click **Actions**, then **Install Signed Certificate**, paste it with any intermediate CA certificates, and click **Install**.
4. Check that the tunnel's status is **Up**.

To use a pre-shared key instead, choose **Pre-shared key** in step 1, enter the key, and skip steps 2 and 3. To renew the certificate, repeat steps 2 and 3.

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
