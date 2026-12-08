---
description: Step-by-step instructions to deploy Ella MOCN on Google Cloud, AWS or Azure, with radios connecting from a site over IPsec.
---

# Deploy in the Cloud

This guide runs Ella MOCN in the cloud while your radios stay on site. Radios reach Ella MOCN through a VPN gateway, and Ella MOCN reaches each operator over IPsec from a fixed public address.

!!! note
    This guide uses cloud instances. Ella MOCN can also run on managed Kubernetes, such as GKE, EKS or AKS. See the [Kubernetes requirements](../reference/system_reqs.md#kubernetes).

=== "Google Cloud"

    <figure markdown="span">
      ![Ella MOCN running in Google Cloud](../images/cloud_gcp.svg){ width="800" }
      <figcaption>Ella MOCN running in Google Cloud</figcaption>
    </figure>

=== "AWS"

    <figure markdown="span">
      ![Ella MOCN running in AWS](../images/cloud_aws.svg){ width="800" }
      <figcaption>Ella MOCN running in AWS</figcaption>
    </figure>

=== "Azure"

    <figure markdown="span">
      ![Ella MOCN running in Azure](../images/cloud_azure.svg){ width="800" }
      <figcaption>Ella MOCN running in Azure</figcaption>
    </figure>

## Prerequisites

- A radio that supports IPsec. Without IPsec on the radio, use an IPsec router at the site.
- An operator ready to connect over IPsec, as in [Connect an Operator](connect_an_operator.md).

=== "Google Cloud"

    - A Google Cloud project and the `gcloud` CLI.

    The examples use `203.0.113.10` for the site's public address, `192.168.1.50` for the radio, `10.128.0.0/20` for the `default` subnet in `us-central1`, and `10.20.0.0/24` for the radio network.

=== "AWS"

    - An AWS account and the `aws` CLI, with the Session Manager plugin.

    The examples use `203.0.113.10` for the site's public address, `192.168.1.50` for the radio, the default VPC (`172.31.0.0/16`) in `us-east-1`, and `172.31.128.0/24` for the radio subnet.

=== "Azure"

    - An Azure subscription and the `az` CLI, with the `bastion` and `ssh` extensions.
    - An SSH key at `~/.ssh/id_ed25519`.

    The examples use `203.0.113.10` for the site's public address, `192.168.1.50` for the radio, and `10.10.0.0/16` for the virtual network in `eastus`, with `10.10.2.0/24` for the radio subnet.

## 1. Prepare the project

=== "Google Cloud"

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

=== "AWS"

    Set the region and find the default VPC:

    ```shell
    export AWS_REGION=us-east-1
    VPC=$(aws ec2 describe-vpcs --filters Name=isDefault,Values=true --query 'Vpcs[0].VpcId' --output text)
    ```

    Create the radio subnet:

    ```shell
    RAN=$(aws ec2 create-subnet --vpc-id $VPC --cidr-block 172.31.128.0/24 --availability-zone us-east-1a \
      --query Subnet.SubnetId --output text)
    ```

    Allow the radio to reach Ella MOCN:

    ```shell
    SG=$(aws ec2 create-security-group --group-name ella-mocn --description "Ella MOCN" --vpc-id $VPC --query GroupId --output text)
    aws ec2 authorize-security-group-ingress --group-id $SG --ip-permissions \
      'IpProtocol=132,IpRanges=[{CidrIp=192.168.1.50/32}]' \
      'IpProtocol=udp,FromPort=2152,ToPort=2152,IpRanges=[{CidrIp=192.168.1.50/32}]' \
      'IpProtocol=icmp,FromPort=-1,ToPort=-1,IpRanges=[{CidrIp=192.168.1.50/32}]'
    ```

    Allow Session Manager to reach the instance:

    ```shell
    aws iam create-role --role-name ella-mocn-ssm --assume-role-policy-document \
      '{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Principal":{"Service":"ec2.amazonaws.com"},"Action":"sts:AssumeRole"}]}'
    aws iam attach-role-policy --role-name ella-mocn-ssm --policy-arn arn:aws:iam::aws:policy/AmazonSSMManagedInstanceCore
    aws iam create-instance-profile --instance-profile-name ella-mocn-ssm
    aws iam add-role-to-instance-profile --instance-profile-name ella-mocn-ssm --role-name ella-mocn-ssm
    ```

    Allocate a fixed address for Ella MOCN:

    ```shell
    read EIP NAT_IP <<< "$(aws ec2 allocate-address --query '[AllocationId,PublicIp]' --output text)"
    echo $NAT_IP
    ```

    The output is Ella MOCN's address towards the operators, e.g. `198.51.100.20`.

=== "Azure"

    Create the resource group:

    ```shell
    az group create -n ella-mocn -l eastus
    G="-g ella-mocn"
    ```

    Create the virtual network, with subnets for Ella MOCN, the radios, the VPN gateway and Bastion:

    ```shell
    az network vnet create $G -n ella-vnet --address-prefixes 10.10.0.0/16 --subnet-name ella --subnet-prefixes 10.10.1.0/24
    az network vnet subnet create $G --vnet-name ella-vnet -n ran --address-prefixes 10.10.2.0/24
    az network vnet subnet create $G --vnet-name ella-vnet -n GatewaySubnet --address-prefixes 10.10.255.0/27
    az network vnet subnet create $G --vnet-name ella-vnet -n AzureBastionSubnet --address-prefixes 10.10.254.0/26
    ```

    Give Ella MOCN internet access through a fixed address:

    ```shell
    az network public-ip create $G -n ella-mocn-nat-ip --sku StandardV2 --allocation-method Static
    az network nat gateway create $G -n ella-mocn-nat --sku StandardV2 --public-ip-addresses ella-mocn-nat-ip
    az network vnet subnet update $G --vnet-name ella-vnet -n ella --nat-gateway ella-mocn-nat
    az network public-ip show $G -n ella-mocn-nat-ip --query ipAddress -o tsv
    ```

    The output is Ella MOCN's address towards the operators, e.g. `198.51.100.20`.

    Create a Bastion host to reach SSH and the UI:

    ```shell
    az network public-ip create $G -n ella-bastion-ip --sku Standard
    az network bastion create $G -n ella-bastion --vnet-name ella-vnet --public-ip-address ella-bastion-ip \
      --sku Standard --enable-tunneling
    ```

## 2. Create the VPN gateway

=== "Google Cloud"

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

=== "AWS"

    Create a virtual private gateway and attach it to the VPC:

    ```shell
    VGW=$(aws ec2 create-vpn-gateway --type ipsec.1 --query VpnGateway.VpnGatewayId --output text)
    aws ec2 attach-vpn-gateway --vpn-gateway-id $VGW --vpc-id $VPC
    until [ "$(aws ec2 describe-vpn-gateways --vpn-gateway-ids $VGW --query 'VpnGateways[0].VpcAttachments[0].State' --output text)" = attached ]; do sleep 5; done
    RT=$(aws ec2 describe-route-tables --filters Name=vpc-id,Values=$VPC Name=association.main,Values=true --query 'RouteTables[0].RouteTableId' --output text)
    aws ec2 enable-vgw-route-propagation --route-table-id $RT --gateway-id $VGW
    ```

    Create a customer gateway for the site, a pre-shared key, the VPN connection, and a route to the radio:

    ```shell
    CGW=$(aws ec2 create-customer-gateway --type ipsec.1 --ip-address 203.0.113.10 --bgp-asn 65000 --query CustomerGateway.CustomerGatewayId --output text)
    head -c 32 /dev/urandom | base64 | tr -d '/+=' | head -c 31 | sed 's/^/k/' > radio-vpn.psk
    T='{"IKEVersions":[{"Value":"ikev2"}],"PreSharedKey":"'$(cat radio-vpn.psk)'","Phase1EncryptionAlgorithms":[{"Value":"AES256"}],"Phase2EncryptionAlgorithms":[{"Value":"AES256"}],"Phase1IntegrityAlgorithms":[{"Value":"SHA2-256"}],"Phase2IntegrityAlgorithms":[{"Value":"SHA2-256"}],"Phase1DHGroupNumbers":[{"Value":14}],"Phase2DHGroupNumbers":[{"Value":14}]}'
    VPN=$(aws ec2 create-vpn-connection --type ipsec.1 --customer-gateway-id $CGW --vpn-gateway-id $VGW \
      --options '{"StaticRoutesOnly":true,"LocalIpv4NetworkCidr":"192.168.1.50/32","RemoteIpv4NetworkCidr":"172.31.128.0/24","TunnelOptions":['"$T,$T"']}' \
      --query VpnConnection.VpnConnectionId --output text)
    aws ec2 create-vpn-connection-route --vpn-connection-id $VPN --destination-cidr-block 192.168.1.50/32
    GW=$(aws ec2 describe-vpn-connections --vpn-connection-ids $VPN --query 'VpnConnections[0].VgwTelemetry[0].OutsideIpAddress' --output text)
    echo $GW
    ```

=== "Azure"

    Create the VPN gateway. This can take 45 minutes:

    ```shell
    az network public-ip create $G -n radio-vpn-ip --sku Standard --zone 1 2 3
    az network vnet-gateway create $G -n radio-vpn --vnet ella-vnet --public-ip-addresses radio-vpn-ip \
      --gateway-type Vpn --vpn-type RouteBased --sku VpnGw1AZ
    GW=$(az network public-ip show $G -n radio-vpn-ip --query ipAddress -o tsv)
    echo $GW
    ```

    Create a local network gateway for the site, a pre-shared key, and the connection:

    ```shell
    az network local-gateway create $G -n radio-site --gateway-ip-address 203.0.113.10 --local-address-prefixes 192.168.1.50/32
    head -c 32 /dev/urandom | base64 | tr -d '/+=' | head -c 32 > radio-vpn.psk
    az network vpn-connection create $G -n radio-tunnel --vnet-gateway1 radio-vpn --local-gateway2 radio-site \
      --shared-key "$(cat radio-vpn.psk)"
    az network vpn-connection ipsec-policy add $G --connection-name radio-tunnel \
      --ike-encryption AES256 --ike-integrity SHA256 --dh-group DHGroup14 \
      --ipsec-encryption AES256 --ipsec-integrity SHA256 --pfs-group PFS2048 \
      --sa-lifetime 27000 --sa-max-size 102400000
    ```

## 3. Create the instance

=== "Google Cloud"

    Create the instance, at `10.128.0.20` on the `default` network and `10.20.0.10` on the radio network:

    ```shell
    gcloud compute instances create ella-mocn --zone us-central1-b \
      --machine-type e2-standard-2 --tags ella-mocn \
      --network-interface subnet=default,private-network-ip=10.128.0.20,no-address \
      --network-interface subnet=mocn-ran,private-network-ip=10.20.0.10,no-address \
      --image-family ubuntu-2404-lts-amd64 --image-project ubuntu-os-cloud \
      --boot-disk-size 20GB
    ```

=== "AWS"

    Create the instance, at `172.31.0.20` on the default subnet and `172.31.128.10` on the radio subnet, and give it the fixed address:

    ```shell
    AMI=$(aws ssm get-parameter --name /aws/service/canonical/ubuntu/server/24.04/stable/current/amd64/hvm/ebs-gp3/ami-id --query Parameter.Value --output text)
    SUBNET=$(aws ec2 describe-subnets --filters Name=vpc-id,Values=$VPC Name=availability-zone,Values=us-east-1a Name=default-for-az,Values=true --query 'Subnets[0].SubnetId' --output text)
    ID=$(aws ec2 run-instances --image-id $AMI --instance-type t3.medium --iam-instance-profile Name=ella-mocn-ssm \
      --network-interfaces "DeviceIndex=0,SubnetId=$SUBNET,PrivateIpAddress=172.31.0.20,Groups=$SG" \
                           "DeviceIndex=1,SubnetId=$RAN,PrivateIpAddress=172.31.128.10,Groups=$SG" \
      --block-device-mappings 'DeviceName=/dev/sda1,Ebs={VolumeSize=20,VolumeType=gp3}' \
      --tag-specifications 'ResourceType=instance,Tags=[{Key=Name,Value=ella-mocn}]' \
      --query 'Instances[0].InstanceId' --output text)
    aws ec2 wait instance-running --instance-ids $ID
    ENI=$(aws ec2 describe-instances --instance-ids $ID --query 'Reservations[0].Instances[0].NetworkInterfaces[?Attachment.DeviceIndex==`0`].NetworkInterfaceId' --output text)
    aws ec2 associate-address --allocation-id $EIP --network-interface-id $ENI
    echo $ID
    ```

=== "Azure"

    Create the instance, at `10.10.1.10` on the `ella` subnet and `10.10.2.10` on the radio subnet:

    ```shell
    az network nic create $G -n ella-mocn-nic0 --vnet-name ella-vnet --subnet ella --private-ip-address 10.10.1.10
    az network nic create $G -n ella-mocn-nic1 --vnet-name ella-vnet --subnet ran --private-ip-address 10.10.2.10
    az vm create $G -n ella-mocn --zone 1 --size Standard_D2as_v7 \
      --image Canonical:ubuntu-24_04-lts:server:latest --nics ella-mocn-nic0 ella-mocn-nic1 \
      --admin-username azureuser --ssh-key-values ~/.ssh/id_ed25519.pub
    ```

## 4. Install Ella MOCN

Connect to the instance:

=== "Google Cloud"

    ```shell
    gcloud compute ssh ella-mocn --zone us-central1-b --tunnel-through-iap
    ```

=== "AWS"

    ```shell
    aws ssm start-session --target $ID
    ```

=== "Azure"

    ```shell
    az network bastion ssh $G -n ella-bastion --target-resource-id $(az vm show $G -n ella-mocn --query id -o tsv) \
      --auth-type ssh-key --username azureuser --ssh-key ~/.ssh/id_ed25519
    ```

Route traffic to the radio through the radio network, with packets small enough for the VPN tunnel:

=== "Google Cloud"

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

=== "AWS"

    ```shell
    sudo tee /etc/netplan/60-ella-mocn.yaml <<'EOF'
    network:
      version: 2
      ethernets:
        ens6:
          dhcp4: true
          routes:
            - to: 192.168.1.50/32
              via: 172.31.128.1
              mtu: 1300
            - to: 192.168.1.50/32
              via: 172.31.128.1
              mtu: 1300
              table: 101
    EOF
    sudo chmod 600 /etc/netplan/60-ella-mocn.yaml
    sudo netplan apply
    ```

=== "Azure"

    ```shell
    sudo tee /etc/netplan/60-ella-mocn.yaml <<'EOF'
    network:
      version: 2
      ethernets:
        eth1:
          dhcp4: true
          routes:
            - to: 192.168.1.50/32
              via: 10.10.2.1
              mtu: 1300
    EOF
    sudo chmod 600 /etc/netplan/60-ella-mocn.yaml
    sudo netplan apply
    ```

Set `RAN_IF` to the instance's interface on the radio network:

=== "Google Cloud"

    ```shell
    RAN_IF=ens5
    ```

=== "AWS"

    ```shell
    RAN_IF=ens6
    ```

=== "Azure"

    ```shell
    RAN_IF=eth1
    ```

Stop the host from forwarding traffic between the radio network and the operators:

```shell
sudo tee /etc/ella-mocn.nft <<EOF
table inet ella-mocn
delete table inet ella-mocn

table inet ella-mocn {
    chain forward {
        type filter hook forward priority filter; policy accept;
        iifname "$RAN_IF" drop
        oifname "$RAN_IF" drop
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
sudo tee /var/snap/ella-mocn/common/mocn.yaml <<EOF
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
    name: $RAN_IF
EOF
```

Start Ella MOCN:

```shell
sudo snap start --enable ella-mocn.mocnd
```

## 5. Open the UI

On your machine, forward the UI:

=== "Google Cloud"

    ```shell
    gcloud compute start-iap-tunnel ella-mocn 5030 --local-host-port=localhost:5030 --zone us-central1-b
    ```

=== "AWS"

    ```shell
    aws ssm start-session --target $ID --document-name AWS-StartPortForwardingSession --parameters portNumber=5030,localPortNumber=5030
    ```

=== "Azure"

    ```shell
    az network bastion tunnel $G -n ella-bastion --target-resource-id $(az vm show $G -n ella-mocn --query id -o tsv) \
      --resource-port 5030 --port 5030
    ```

Open `http://localhost:5030` and create the first user.

## 6. Connect the operator

1. Give the operator Ella MOCN's address from step 1, e.g. `198.51.100.20`, to accept on its SeGW.
2. Connect the operator as in [Connect an Operator](connect_an_operator.md). With **Pre-shared key**, set **Local ID** to Ella MOCN's address from step 1.
3. Check the operator's user plane, as in [Enable User-Plane Aggregation](enable_user_plane_aggregation.md#check-the-operators-user-plane).

## 7. Connect the radio

Give the radio a static address on the site network, e.g. `192.168.1.50/24` with gateway `192.168.1.1`.

Configure an IPsec tunnel on the radio:

=== "Google Cloud"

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

    Set the radio's MME (4G) or AMF (5G) address to `10.20.0.10`.

=== "AWS"

    | Setting | Value |
    |---|---|
    | Peer | The tunnel's outside address (`$GW`) |
    | IKE version | IKEv2 |
    | Authentication | The pre-shared key in `radio-vpn.psk` |
    | Local ID | The site's public address, e.g. `203.0.113.10` |
    | Remote ID | The tunnel's outside address |
    | Local subnet | `192.168.1.50/32` |
    | Remote subnet | `172.31.128.0/24` |
    | IKE and ESP | AES-256, SHA-256, DH group 14 (MODP 2048) |
    | IKE lifetime | 8 h or less |
    | IPsec SA lifetime | 1 h or less |

    Set the radio's MME (4G) or AMF (5G) address to `172.31.128.10`.

=== "Azure"

    | Setting | Value |
    |---|---|
    | Peer | The VPN gateway address (`$GW`) |
    | IKE version | IKEv2 |
    | Authentication | The pre-shared key in `radio-vpn.psk` |
    | Local ID | The site's public address, e.g. `203.0.113.10` |
    | Remote ID | The VPN gateway address |
    | Local subnet | `192.168.1.50/32` |
    | Remote subnet | `10.10.0.0/16` |
    | IKE and ESP | AES-256, SHA-256, DH group 14 (MODP 2048) |
    | IKE lifetime | 8 h or less |
    | IPsec SA lifetime | 7.5 h or less |

    Set the radio's MME (4G) or AMF (5G) address to `10.10.2.10`.

Broadcast one of the operator's PLMNs on the radio, then restart it.

## 8. Verify

Check that the tunnel to the site is up:

=== "Google Cloud"

    ```shell
    gcloud compute vpn-tunnels describe radio-tunnel $R --format='value(status)'
    ```

    The output is `ESTABLISHED`.

=== "AWS"

    ```shell
    aws ec2 describe-vpn-connections --vpn-connection-ids $VPN --query 'VpnConnections[0].VgwTelemetry[0].Status' --output text
    ```

    The output is `UP`.

=== "Azure"

    ```shell
    az network vpn-connection show $G -n radio-tunnel --query connectionStatus -o tsv
    ```

    The output is `Connected`.

In the UI:

1. In **Radios**, the radio's status is **Up**.
2. In **Operators**, open the operator. The tunnel's status is **Up**, the MME or AMF's status is **Up**, and **Status** in **User Plane** is **Ready**.
