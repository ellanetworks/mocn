---
description: Step-by-step instructions to replace the encryption key of Ella MOCN.
---

# Change the Encryption Key

Replace the [encryption key](../explanation/encryption_at_rest.md) with a new key file, or with a key on an HSM.

=== "Snap"

    ## 1. Switch to the new key

    Keep the current key as the previous key, and create a new one:

    ```shell
    sudo mv /var/snap/ella-mocn/common/encryption.key /var/snap/ella-mocn/common/encryption-previous.key
    openssl rand -base64 32 | sudo install -m 0600 /dev/stdin /var/snap/ella-mocn/common/encryption.key
    ```

    Add to `/var/snap/ella-mocn/common/mocn.yaml`:

    ```yaml
    encryption:
      previous_key:
        file:
          path: /var/snap/ella-mocn/common/encryption-previous.key
    ```

    Restart Ella MOCN:

    ```shell
    sudo snap restart ella-mocn.mocnd
    ```

    ## 2. Verify

    ```shell
    sudo snap logs -n all ella-mocn.mocnd | grep retire_encryption_key
    ```

    ## 3. Remove the previous key

    Remove the `encryption` block from `mocn.yaml`.

    Keep a copy of `encryption-previous.key` for the backups taken before the change, and delete it from the host.

=== "Binary, to an HSM"

    ## 1. Prepare the HSM

    Follow steps 1 and 3 of [Use an HSM](use_an_hsm.md).

    ## 2. Switch to the HSM key

    Add the `encryption` block of [Use an HSM](use_an_hsm.md), step 2, with the current key file as the previous key:

    ```yaml
    encryption:
      key:
        type: pkcs11
        pkcs11:
          library: /usr/lib/x86_64-linux-gnu/pkcs11/yubihsm_pkcs11.so
          token_label: YubiHSM
          pin_file: /etc/ella-mocn/hsm.pin
          key_label: ella-mocn
          mechanism: rsa-oaep
      previous_key:
        file:
          path: /var/lib/mocn/encryption.key
    ```

    The current key file is `encryption.key`, in the directory of `db.path`. Restart Ella MOCN.

    ## 3. Verify

    Ella MOCN logs `retire_encryption_key`.

    ## 4. Remove the previous key

    Remove `previous_key` from the configuration file, and delete the previous key file.

    Keep a copy of the previous key file for the backups taken before the change.

=== "Kubernetes"

    ## 1. Keep the current key as the previous key

    ```shell
    kubectl get secret ella-mocn-encryption -n ella -o jsonpath='{.data.key}' | base64 -d > encryption-previous.key
    kubectl create secret generic ella-mocn-encryption-previous -n ella --from-file=key=encryption-previous.key
    helm upgrade ella-mocn oci://ghcr.io/ellanetworks/charts/ella-mocn --namespace ella --reuse-values \
      --set encryption.previousSecretName=ella-mocn-encryption-previous
    kubectl rollout status statefulset/ella-mocn -n ella
    ```

    ## 2. Replace the key

    ```shell
    kubectl create secret generic ella-mocn-encryption -n ella --from-literal=key="$(openssl rand -base64 32)" \
      --dry-run=client -o yaml | kubectl apply -f -
    kubectl rollout restart statefulset/ella-mocn -n ella
    kubectl rollout status statefulset/ella-mocn -n ella
    ```

    ## 3. Verify

    ```shell
    kubectl logs -n ella ella-mocn-0 | grep retire_encryption_key
    ```

    ## 4. Remove the previous key

    ```shell
    helm upgrade ella-mocn oci://ghcr.io/ellanetworks/charts/ella-mocn --namespace ella --reuse-values \
      --set encryption.previousSecretName=
    ```

    Keep `encryption-previous.key` for the backups taken before the change, and delete the Secret:

    ```shell
    kubectl delete secret ella-mocn-encryption-previous -n ella
    ```
