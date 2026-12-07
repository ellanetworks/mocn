---
description: Step-by-step instructions to install Ella MOCN.
---

# Install

Choose one of the installation methods below.

=== "Snap (Recommended)"

    Install the Ella MOCN snap:

    ```shell
    sudo snap install ella-mocn
    sudo snap connect ella-mocn:network-control
    ```

    Configure Ella MOCN:

    ```shell
    sudo vim /var/snap/ella-mocn/common/mocn.yaml
    ```

    Start Ella MOCN:

    ```shell
    sudo snap start --enable ella-mocn.mocnd
    ```

=== "Binary"

    The binary does not include IPsec to operators. To connect operators over IPsec, use the snap, Docker or Kubernetes.

    Download and extract Ella MOCN (replace `amd64` with `arm64` on arm64 hosts):

    ```shell
    curl -L https://github.com/ellanetworks/mocn/releases/latest/download/ella-mocn-linux-amd64.tar.gz | tar xz
    cd ella-mocn-linux-amd64
    ```

    Configure Ella MOCN:

    ```shell
    vim mocn.yaml
    ```

    Start Ella MOCN:

    ```shell
    ./mocn --config mocn.yaml
    ```

=== "Source"

    A build from source does not include IPsec to operators. To connect operators over IPsec, use the snap, Docker or Kubernetes.

    Install the required dependencies:

    ```shell
    sudo snap install go --channel=1.27/stable --classic
    sudo snap install node --channel=24/stable --classic
    sudo apt update
    sudo apt -y install gcc
    ```

    Clone the Ella MOCN repository:

    ```shell
    git clone https://github.com/ellanetworks/mocn.git
    cd mocn
    ```

    Build the frontend:

    ```shell
    npm install --prefix ui
    npm run build --prefix ui
    ```

    Build Ella MOCN:

    ```shell
    go build -o mocn -ldflags "-s -w -X github.com/ellanetworks/mocn/version.GitCommit=$(git rev-parse HEAD)" ./cmd/mocn
    ```

    Configure Ella MOCN:

    ```shell
    vim mocn.yaml
    ```

    Start Ella MOCN:

    ```shell
    ./mocn --config mocn.yaml
    ```

=== "Docker"

    Create a new directory:

    ```shell
    mkdir ella-mocn
    cd ella-mocn
    ```

    Copy the following file into this directory:

    ```yaml title="docker-compose.yaml"
    configs:
      ella_mocn_config:
        content: |
          logging:
            level: info
          db:
            path: /data/mocn.db
          api:
            address: 0.0.0.0
            port: 5030
          ran:
            signalling:
              address: 0.0.0.0
              s1_port: 36412
              ng_port: 38412

    services:
      ella-mocn:
        image: ghcr.io/ellanetworks/ella-mocn:latest
        configs:
          - source: ella_mocn_config
            target: /mocn.yaml
        entrypoint: /bin/mocn --config /mocn.yaml
        restart: unless-stopped
        network_mode: host
        cap_add: [NET_ADMIN]
        volumes:
          - ella-mocn-data:/data

    volumes:
      ella-mocn-data:
    ```

    Start the Ella MOCN container:

    ```shell
    docker compose up -d
    ```

=== "Kubernetes"

    Ensure your Kubernetes cluster meets the [Kubernetes requirements](../reference/system_reqs.md#kubernetes).

    Create `values.yaml`. To give Ella MOCN an S1 and NG address on the radios' network, set `address` to that address and `master` to the host interface that connects to your radios:

    ```yaml
    ran:
      address: 192.168.252.7/24
      networkAttachment:
        master: eth1
    ```

    To expose S1 and NG through a Service on the pod network instead, set the Service type:

    ```yaml
    ran:
      service:
        type: LoadBalancer
    ```

    Create the namespace, with the `privileged` Pod Security level:

    ```shell
    kubectl create namespace ella
    kubectl label namespace ella pod-security.kubernetes.io/enforce=privileged
    ```

    Deploy Ella MOCN:

    ```shell
    helm install ella-mocn oci://ghcr.io/ellanetworks/charts/ella-mocn --namespace ella -f values.yaml
    ```

    Open the UI and API on your machine:

    ```shell
    kubectl -n ella port-forward service/ella-mocn 5030:5030
    ```

    The UI and API are at `http://localhost:5030`. See the [chart reference](https://github.com/ellanetworks/mocn/tree/main/charts/ella-mocn) for all values.

Ella MOCN's UI and API are at `http://<host-ip>:5030`. Open the UI and create the first user.

See the [configuration reference](../reference/config_file.md) for all options.
