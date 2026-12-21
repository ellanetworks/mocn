#!/usr/bin/env bash
set -euo pipefail
: "${RAN_IP:?}" "${OP_IP:?}" "${RAN_GW:?}" "${OP_GW:?}"
TREX=/opt/v3.08
ifof() { ip -4 -o addr show | awk -v a="$1" 'index($4,a"/")==1{print $2}'; }
pci_of() { basename "$(readlink -f "/sys/class/net/$1/device")"; }
if [ -n "$(ifof "$RAN_IP")" ]; then
  RANIF=$(ifof "$RAN_IP"); OPIF=$(ifof "$OP_IP")
  PRAN=$(pci_of "$RANIF"); POP=$(pci_of "$OPIF")
  DRIVER=$(basename "$(readlink -f "/sys/class/net/$RANIF/device/driver")")
  echo "$PRAN $POP $DRIVER" | sudo tee /etc/trex-ports >/dev/null
fi
read -r PRAN POP DRIVER < /etc/trex-ports
threads=$(seq -s, 2 $(( $(nproc) - 1 )))
sudo tee /etc/trex_cfg.yaml >/dev/null <<YAML
- version: 2
  interfaces: ["${PRAN#0000:}", "${POP#0000:}"]
  port_limit: 2
  rx_desc: 4096
  tx_desc: 4096
  port_info:
    - ip: $RAN_IP
      default_gw: $RAN_GW
    - ip: $OP_IP
      default_gw: $OP_GW
  platform:
    master_thread_id: 0
    latency_thread_id: 1
    dual_if:
      - socket: 0
        threads: [$threads]
  memory:
    mbuf_64: 409600
    mbuf_128: 409600
    mbuf_256: 204800
    mbuf_512: 204800
    mbuf_1024: 204800
    mbuf_2048: 600000
    mbuf_4096: 20000
    traffic_mbuf_64: 409600
    traffic_mbuf_128: 409600
    traffic_mbuf_256: 204800
    traffic_mbuf_512: 204800
    traffic_mbuf_1024: 204800
    traffic_mbuf_2048: 204800
    dp_flows: 1048576
YAML
for p in "$PRAN" "$POP"; do
  n=$(ls "/sys/bus/pci/devices/$p/net" 2>/dev/null || true)
  [ -n "$n" ] && sudo ip link set "$n" down
done
if [ "$DRIVER" = ena ]; then
  lsmod | grep -q '^igb_uio ' || { sudo modprobe uio; sudo insmod /opt/igb_uio.ko wc_activate=1; }
  BIND=igb_uio
else
  sudo modprobe vfio-pci
  echo 1 | sudo tee /sys/module/vfio/parameters/enable_unsafe_noiommu_mode >/dev/null
  BIND=vfio-pci
fi
cd "$TREX" && sudo ./dpdk_nic_bind.py -b "$BIND" "$PRAN" "$POP" >/dev/null
echo "trex ports: $PRAN $POP driver=$DRIVER bound=$BIND"
