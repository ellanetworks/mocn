---
description: Step-by-step instructions to back up and restore Ella MOCN.
---

# Back Up and Restore

Keep a copy of the [encryption key](../explanation/encryption_at_rest.md), apart from the backups. Store and transfer backups encrypted.

## Back up the encryption key

=== "Snap"

    ```shell
    sudo cp /var/snap/ella-mocn/common/encryption.key encryption.key
    ```

=== "Binary or Source"

    Copy `encryption.key`, in the directory of `db.path` in the [configuration file](../reference/config_file.md).

=== "Docker"

    In the directory of `docker-compose.yaml`:

    ```shell
    D="$(docker volume inspect -f '{{.Mountpoint}}' ella-mocn_ella-mocn-data)"
    sudo cp "$D/encryption.key" encryption.key
    ```

=== "Kubernetes"

    ```shell
    kubectl get secret ella-mocn-encryption -n ella -o jsonpath='{.data.key}' | base64 -d > encryption.key
    ```

With an HSM, keep a copy of the key on another HSM.

## Back up

On Kubernetes, first open the API with `kubectl -n ella port-forward service/ella-mocn 5030:5030`, and use `localhost` as `<host-ip>`.

1. Create an API token for an admin: in **Users**, open the user, and in **API Tokens**, click **Create Token**.

2. Download a backup:

    ```shell
    curl -OJ http://<host-ip>:5030/api/v1/backup \
      -H "Authorization: Bearer ellamocn_..."
    ```

    This saves `mocn-backup-<time>.tar.gz`.

## Restore

1. Log in as an admin, and keep the token:

    ```shell
    TOKEN=$(curl -s http://<host-ip>:5030/api/v1/auth/login \
      -H "Content-Type: application/json" \
      -d '{"email": "admin@example.com", "password": "..."}' | jq -r .result.token)
    ```

2. Restore the backup:

    ```shell
    curl http://<host-ip>:5030/api/v1/restore \
      -H "Authorization: Bearer $TOKEN" \
      -H "Content-Type: application/gzip" \
      --data-binary @mocn-backup-<time>.tar.gz
    ```

A backup taken before a [change of encryption key](change_the_encryption_key.md) needs the old key as `encryption.previous_key`.

## Disaster recovery

Use this procedure when the host or the data of Ella MOCN was lost.

1. Install Ella MOCN on a new host, as in [Install](install.md), with the saved encryption key in place before its first start:

    === "Snap"

        ```shell
        sudo install -m 0600 encryption.key /var/snap/ella-mocn/common/encryption.key
        ```

    === "Binary or Source"

        Copy `encryption.key`, with mode `0600`, into the directory of `db.path`.

    === "Docker"

        ```shell
        docker volume create ella-mocn_ella-mocn-data
        D="$(docker volume inspect -f '{{.Mountpoint}}' ella-mocn_ella-mocn-data)"
        sudo install -m 0600 encryption.key "$D/encryption.key"
        ```

    === "Kubernetes"

        ```shell
        kubectl create secret generic ella-mocn-encryption -n ella --from-file=key=encryption.key
        ```

2. Open the UI and initialize it with a temporary user.
3. Restore the backup with that user, as in [Restore](#restore).
