# Back Up and Restore

Keep a copy of the [encryption key](<https://docs.ellanetworks.com/mocn/explanation/encryption_at_rest/index.md>), apart from the backups. Store and transfer backups encrypted.

## Back up the encryption key

```
sudo cp /var/snap/ella-mocn/common/encryption.key encryption.key
```

Copy `encryption.key`, in the directory of `db.path` in the [configuration file](<https://docs.ellanetworks.com/mocn/reference/config_file/index.md>).

In the directory of `docker-compose.yaml`:

```
docker compose cp ella-mocn:/data/encryption.key encryption.key
```

```
kubectl get secret ella-mocn-encryption -n ella -o jsonpath='{.data.key}' | base64 -d > encryption.key
```

With an HSM, keep a copy of the key on another HSM.

## Back up

On Kubernetes, first open the API with `kubectl -n ella port-forward service/ella-mocn 5030:5030`, and use `localhost` as `<host-ip>`.

1. Create an API token for an admin: in **Users**, open the user, and in **API Tokens**, click **Create Token**.
2. Download a backup:

   ```
   curl -OJ http://<host-ip>:5030/api/v1/backup \
     -H "Authorization: Bearer ellamocn_..."
   ```

   This saves `mocn-backup-<time>.tar.gz`.

## Restore

1. Log in as an admin, and keep the token:

   ```
   TOKEN=$(curl -s http://<host-ip>:5030/api/v1/auth/login \
     -H "Content-Type: application/json" \
     -d '{"email": "admin@example.com", "password": "..."}' | jq -r .result.token)
   ```
2. Restore the backup:

   ```
   curl http://<host-ip>:5030/api/v1/restore \
     -H "Authorization: Bearer $TOKEN" \
     -H "Content-Type: application/gzip" \
     --data-binary @mocn-backup-<time>.tar.gz
   ```

A backup taken before a [change of encryption key](<https://docs.ellanetworks.com/mocn/how_to/change_the_encryption_key/index.md>) needs the old key as `encryption.previous_key`.

## Disaster recovery

Use this procedure when the host or the data of Ella MOCN was lost.

1. Install Ella MOCN on a new host, as in [Install](<https://docs.ellanetworks.com/mocn/how_to/install/index.md>), with the saved encryption key in place before its first start:

   ```
   sudo install -m 0600 encryption.key /var/snap/ella-mocn/common/encryption.key
   ```

   Copy `encryption.key`, with mode `0600`, into the directory of `db.path`.

   ```
   docker volume create ella-mocn_ella-mocn-data
   D="$(docker volume inspect -f '{{.Mountpoint}}' ella-mocn_ella-mocn-data)"
   sudo install -m 0600 encryption.key "$D/encryption.key"
   ```

   ```
   kubectl create secret generic ella-mocn-encryption -n ella --from-file=key=encryption.key
   ```
2. Open the UI and initialize it with a temporary user.
3. Restore the backup with that user, as in [Restore](<#restore>).
