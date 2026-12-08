---
description: Step-by-step instructions to deploy Ella MOCN on Google Cloud, with radios connecting from a site over IPsec.
---

# Deploy in the Cloud

This guide runs Ella MOCN on Google Cloud while your radios stay on site. Radios reach Ella MOCN through a VPN gateway, and Ella MOCN reaches each operator over IPsec through Cloud NAT.

!!! note
    This guide uses cloud instances. Ella MOCN can also run on managed Kubernetes, such as GKE or EKS. See the [Kubernetes requirements](../reference/system_reqs.md#kubernetes).

## Prerequisites

- A Google Cloud project and the `gcloud` CLI.
- A radio that supports IPsec. Without IPsec on the radio, use an IPsec router at the site.
- An operator ready to connect over IPsec, as in [Connect an Operator](connect_an_operator.md).

The examples use `203.0.113.10` for the site's public address, `192.168.1.50` for the radio, `10.128.0.0/20` for the `default` subnet in `us-central1`, and `10.20.0.0/24` for the radio network.

## 1. Prepare the project

Set the project and region:

```shell
gcloud config set project <project>
R="--region us-central1"
```

Create the radio network:

```shell
gcloud compute networks create mocn-ran --subnet-mode custom
gcloud compute networks subnets create mocn-ran --network mocn-ran --range 10.20.0.0/24 $R
```

Allow the radio to reach Ella MOCN:

```shell
gcloud compute firewall-rules create mocn-ran-allow-radio --network mocn-ran \
  --allow sctp:36412,sctp:38412,udp:2152,icmp \
  --source-ranges 192.168.1.50/32 --target-tags ella-mocn
```

Allow Identity-Aware Proxy (IAP) to reach SSH and the UI:

```shell
gcloud compute firewall-rules create ella-mocn-allow-iap --network default \
  --allow tcp:22,tcp:5030 --source-ranges 35.235.240.0/20 --target-tags ella-mocn
```

Give Ella MOCN internet access through a fixed address:

```shell
gcloud compute addresses create ella-mocn-nat-ip $R
gcloud compute routers create ella-mocn-router --network default $R
gcloud compute routers nats create ella-mocn-nat --router ella-mocn-router $R \
  --nat-external-ip-pool ella-mocn-nat-ip --nat-all-subnet-ip-ranges
gcloud compute addresses describe ella-mocn-nat-ip $R --format='value(address)'
```

The output is Ella MOCN's address towards the operators, e.g. `198.51.100.20`.

## 2. Create the VPN gateway

Create a Classic VPN gateway on the radio network:

```shell
gcloud compute addresses create radio-vpn-ip $R
GW=$(gcloud compute addresses describe radio-vpn-ip $R --format='value(address)')
echo $GW
gcloud compute target-vpn-gateways create radio-vpn --network mocn-ran $R
gcloud compute forwarding-rules create radio-vpn-esp $R --address $GW --target-vpn-gateway radio-vpn --ip-protocol ESP
gcloud compute forwarding-rules create radio-vpn-udp500 $R --address $GW --target-vpn-gateway radio-vpn --ip-protocol UDP --ports 500
gcloud compute forwarding-rules create radio-vpn-udp4500 $R --address $GW --target-vpn-gateway radio-vpn --ip-protocol UDP --ports 4500
```

Create a pre-shared key, the tunnel, and a route to the radio:

```shell
head -c 32 /dev/urandom | base64 | tr -d '/+=' | head -c 32 > radio-vpn.psk
gcloud compute vpn-tunnels create radio-tunnel $R --target-vpn-gateway radio-vpn \
  --peer-address 203.0.113.10 --ike-version 2 --shared-secret "$(cat radio-vpn.psk)" \
  --local-traffic-selector 10.20.0.0/24 --remote-traffic-selector 192.168.1.50/32
gcloud compute routes create radio-route --network mocn-ran --destination-range 192.168.1.50/32 \
  --next-hop-vpn-tunnel radio-tunnel --next-hop-vpn-tunnel-region us-central1
```

## 3. Create the instance

Create the instance, at `10.128.0.20` on the `default` network and `10.20.0.10` on the radio network:

```shell
gcloud compute instances create ella-mocn --zone us-central1-b \
  --machine-type e2-standard-2 --tags ella-mocn \
  --network-interface subnet=default,private-network-ip=10.128.0.20,no-address \
  --network-interface subnet=mocn-ran,private-network-ip=10.20.0.10,no-address \
  --image-family ubuntu-2404-lts-amd64 --image-project ubuntu-os-cloud \
  --boot-disk-size 20GB
```

## 4. Install Ella MOCN

Connect to the instance:

```shell
gcloud compute ssh ella-mocn --zone us-central1-b --tunnel-through-iap
```

Route traffic to the radio through the radio network, with packets small enough for the VPN tunnel:

```shell
sudo tee /etc/netplan/60-ella-mocn.yaml <<'EOF'
network:
  version: 2
  ethernets:
    ens5:
      dhcp4: true
      routes:
        - to: 192.168.1.50/32
          via: 10.20.0.1
          mtu: 1300
EOF
sudo chmod 600 /etc/netplan/60-ella-mocn.yaml
sudo netplan apply
```

Stop the host from forwarding traffic between the radio network and the operators:

```shell
sudo tee /etc/ella-mocn.nft <<'EOF'
table inet ella-mocn
delete table inet ella-mocn

table inet ella-mocn {
    chain forward {
        type filter hook forward priority filter; policy accept;
        iifname "ens5" drop
        oifname "ens5" drop
        iifname "xfrm-*" oifname "xfrm-*" drop
    }
}
EOF
echo 'include "/etc/ella-mocn.nft"' | sudo tee -a /etc/nftables.conf
sudo systemctl enable nftables
sudo nft -f /etc/ella-mocn.nft
```

Install Ella MOCN:

```shell
sudo snap install ella-mocn
sudo snap connect ella-mocn:network-control
sudo snap connect ella-mocn:mount-observe
```

Configure Ella MOCN, with user-plane aggregation on the radio network:

```shell
sudo tee /var/snap/ella-mocn/common/mocn.yaml <<'EOF'
logging:
  level: info
db:
  path: /var/snap/ella-mocn/common/mocn.db
api:
  address: 0.0.0.0
  port: 5030
ran:
  signalling:
    address: 0.0.0.0
    s1_port: 36412
    ng_port: 38412
  user_plane:
    enabled: true
    name: ens5
EOF
```

Start Ella MOCN:

```shell
sudo snap start --enable ella-mocn.mocnd
```

## 5. Open the UI

On your machine, forward the UI through IAP:

```shell
gcloud compute start-iap-tunnel ella-mocn 5030 --local-host-port=localhost:5030 --zone us-central1-b
```

Open `http://localhost:5030` and create the first user.

## 6. Connect the operator

1. Give the operator Ella MOCN's address from step 1, e.g. `198.51.100.20`, to accept on its SeGW.
2. Connect the operator as in [Connect an Operator](connect_an_operator.md). With **Pre-shared key**, set **Local ID** to Ella MOCN's address from step 1.
3. Check the operator's user plane, as in [Enable User-Plane Aggregation](enable_user_plane_aggregation.md#check-the-operators-user-plane).

## 7. Connect the radio

Give the radio a static address on the site network, e.g. `192.168.1.50/24` with gateway `192.168.1.1`.

Configure an IPsec tunnel on the radio:

| Setting | Value |
|---|---|
| Peer | The VPN gateway address (`$GW`) |
| IKE version | IKEv2 |
| Authentication | The pre-shared key in `radio-vpn.psk` |
| Local ID | The site's public address, e.g. `203.0.113.10` |
| Remote ID | The VPN gateway address |
| Local subnet | `192.168.1.50/32` |
| Remote subnet | `10.20.0.0/24` |
| IKE and ESP | AES-256, SHA-256, DH group 14 (MODP 2048) |
| IKE lifetime | 10 h or less |
| IPsec SA lifetime | 3 h or less |

Set the radio's MME (4G) or AMF (5G) address to `10.20.0.10`, broadcast one of the operator's PLMNs, then restart the radio.

## 8. Verify

Check that the tunnel to the site is up:

```shell
gcloud compute vpn-tunnels describe radio-tunnel $R --format='value(status)'
```

The output is `ESTABLISHED`.

In the UI:

1. In **Radios**, the radio's status is **Up**.
2. In **Operators**, open the operator. The tunnel's status is **Up**, the MME or AMF's status is **Up**, and **Status** in **User Plane** is **Ready**.
