#!/usr/bin/env bash
set -euo pipefail
: "${MOCN_WAN:?}" "${SEGW_ADDRS:?}" "${MMES:?}" "${GWS:?}" "${INNER:?}" "${PSK:?}" "${WAN_IP:?}" "${OP_IP:?}"
read -r -a addrs <<<"$SEGW_ADDRS"; read -r -a mmes <<<"$MMES"; read -r -a gws <<<"$GWS"; read -r -a inner <<<"$INNER"
ifof() { ip -4 -o addr show | awk -v a="$1" 'index($4,a"/")==1{print $2}'; }
maxq() { ethtool -l "$1" | awk '/maximums/{f=1} /Current/{f=0} f&&/^(RX|Combined):/{if($2+0>m)m=$2+0} END{print m}'; }
WAN=$(ifof "$WAN_IP"); OP=$(ifof "$OP_IP")
for i in $WAN $OP; do
  sudo ethtool -L "$i" combined "$(maxq "$i")"
  rmax=$(ethtool -g "$i" | awk '/maximums/{f=1} f&&/^RX:/{print $2; exit}')
  sudo ethtool -G "$i" rx "$rmax" 2>/dev/null || true
done
sleep 3
for a in "${addrs[@]}"; do ip -4 -o addr show | grep -q " $a/" || sudo ip addr add "$a/24" dev "$WAN"; done
sudo sysctl -qw net.ipv4.ip_forward=1 net.core.netdev_max_backlog=182757
for i in all default $WAN $OP; do sudo sysctl -qw net.ipv4.conf.$i.rp_filter=0; done
sudo systemctl stop irqbalance 2>/dev/null || true
cpu=0
for irq in $(grep -E "$WAN|$OP" /proc/interrupts | awk -F: '{print $1}'); do
  echo $cpu | sudo tee /proc/irq/$irq/smp_affinity_list >/dev/null 2>&1 || true
  cpu=$(( (cpu + 1) % $(nproc) ))
done
sudo mkdir -p /etc/swanctl /run/charon
{
  echo "connections {"
  for k in "${!addrs[@]}"; do
    cat <<CONN
  op$k {
    version = 2
    local_addrs = ${addrs[$k]}
    remote_addrs = $MOCN_WAN
    proposals = aes128gcm16-prfsha256-ecp256
    local { auth = psk
      id = ${addrs[$k]} }
    remote { auth = psk
      id = $MOCN_WAN }
    children {
      net {
        local_ts = ${mmes[$k]}/32, ${gws[$k]}/30
        remote_ts = ${inner[$k]}/32
        esp_proposals = aes128gcm16-ecp256-esn-noesn
        replay_window = 1024
      }
    }
  }
CONN
  done
  echo "}"
  echo "secrets {"
  for k in "${!addrs[@]}"; do
    printf '  ike-op%d {\n    id-1 = %s\n    id-2 = %s\n    secret = "%s"\n  }\n' "$k" "${addrs[$k]}" "$MOCN_WAN" "$PSK"
  done
  echo "}"
} | sudo tee /etc/swanctl/swanctl.conf >/dev/null
sudo pkill -x charon 2>/dev/null || true
sleep 1
(sudo setsid nohup /usr/lib/ipsec/charon > /tmp/perf/charon.log 2>&1 < /dev/null &)
for _ in $(seq 30); do sudo swanctl --stats >/dev/null 2>&1 && break; sleep 1; done
sudo swanctl --load-all | tail -2
