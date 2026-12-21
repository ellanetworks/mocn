#!/usr/bin/env bash
set -euo pipefail
: "${MGMT_IP:?}" "${RAN_IP:?}" "${OP_IP:?}"
QDISC=${QDISC:-default}
ifof() { ip -4 -o addr show | awk -v a="$1" 'index($4,a"/")==1{print $2}'; }
cidr() { ip -4 -o addr show | awk -v a="$1" 'index($4,a"/")==1{print $4}'; }
maxq() { ethtool -l "$1" | awk '/maximums/{f=1} /Current/{f=0} f&&/^(RX|Combined):/{if($2+0>m)m=$2+0} END{print m}'; }
RAN=$(ifof "$RAN_IP"); OP=$(ifof "$OP_IP"); WAN=""
if [ -n "${WAN_IP:-}" ]; then
  WAN=$(ifof "$WAN_IP")
  if [ -z "$WAN" ]; then
    WAN=$(for i in $(ls /sys/class/net); do [ -e "/sys/class/net/$i/device" ] && [ -z "$(ip -4 -o addr show dev "$i")" ] && echo "$i"; done | head -1 || true)
    sudo ip link set "$WAN" up
    sudo ip addr add "$WAN_IP/24" dev "$WAN"
  fi
fi
sudo systemctl stop mocn 2>/dev/null || true
sudo install -m 0755 /tmp/perf/mocn /usr/local/bin/mocn
sudo rm -rf /var/lib/mocn-perf
sudo mkdir -p /etc/mocn-perf /var/lib/mocn-perf
sudo tee /etc/mocn-perf/mocn.yaml >/dev/null <<YAML
logging:
  level: info
db:
  path: /var/lib/mocn-perf/mocn.db
api:
  address: 0.0.0.0
  port: 5030
ran:
  signalling:
    address: $MGMT_IP
  user_plane:
    enabled: true
    name: $RAN
YAML
sudo tee /etc/nftables.conf >/dev/null <<'NFT'
flush ruleset
table inet filter {
	chain input {
		type filter hook input priority filter;
	}
	chain forward {
		type filter hook forward priority filter; policy drop;
	}
	chain output {
		type filter hook output priority filter;
	}
}
NFT
sudo nft -f /etc/nftables.conf
for i in $RAN $OP $WAN; do
  sudo ethtool -L "$i" combined "$(maxq "$i")"
  sudo ip link set "$i" txqueuelen 10000
  [ "$i" = "$WAN" ] || sudo ip link set "$i" mtu 1500
  rmax=$(ethtool -g "$i" | awk '/maximums/{f=1} f&&/^RX:/{print $2; exit}')
  sudo ethtool -G "$i" rx "$rmax" 2>/dev/null || true
done
sleep 3
for p in "$RAN $(cidr "$RAN_IP") $RAN_IP" "$OP $(cidr "$OP_IP") $OP_IP"; do
  set -- $p
  net=$(python3 -c 'import ipaddress,sys; print(ipaddress.ip_interface(sys.argv[1]).network)' "$2")
  sudo ip route replace "$net" dev "$1" proto kernel scope link src "$3" metric 50
done
if [ "$QDISC" = fifo ]; then
  for i in $RAN $OP $WAN; do
    sudo tc qdisc replace dev "$i" root handle 1: mq
    n=$(ls -d /sys/class/net/$i/queues/tx-* | wc -l)
    for q in $(seq 1 "$n"); do sudo tc qdisc replace dev "$i" parent 1:$(printf '%x' "$q") pfifo_fast; done
  done
fi
sudo sysctl -qw net.core.netdev_max_backlog=182757
sudo systemctl stop irqbalance 2>/dev/null || true
cpu=0
for irq in $(grep -E "$(echo $RAN $OP $WAN | tr ' ' '|')" /proc/interrupts | awk -F: '{print $1}'); do
  echo $cpu | sudo tee /proc/irq/$irq/smp_affinity_list >/dev/null 2>&1 || true
  cpu=$(( (cpu + 1) % $(nproc) ))
done
sudo tee /etc/systemd/system/mocn.service >/dev/null <<UNIT
[Service]
ExecStart=/usr/local/bin/mocn -config /etc/mocn-perf/mocn.yaml
Restart=no
LimitMEMLOCK=infinity
UNIT
sudo systemctl daemon-reload
sudo systemctl start mocn
for _ in $(seq 1 60); do curl -sf localhost:5030/api/v1/livez >/dev/null && break; sleep 1; done
echo "mocn=$(systemctl is-active mocn) cpus=$(nproc) ran=$RAN op=$OP queues=$(ethtool -l "$RAN" | awk '/Current/{f=1} f&&/^(RX|Combined):/&&$2+0>0{print $2; exit}') qdisc=$(tc qdisc show dev "$RAN" | awk 'NR==2{print $2}')"
