#!/usr/bin/env bash
ifof() { ip -4 -o addr show | awk -v a="$1" 'index($4,a"/")==1{print $2}'; }
RAN=$(ifof "$RAN_IP"); OP=$(ifof "$OP_IP")
drops=$(curl -s localhost:5030/api/v1/metrics | awk '$1 ~ /^ellamocn_user_plane_dropped_packets_total/ {s+=$2} END{printf "%d", s}')
read -r cpu idle <<<"$(awk '$1=="cpu"{printf "%d %d", $4+$7+$8, $5+$6}' /proc/stat)"
ncpu=$(nproc)
sum() { echo "$2" | awk -v k="$1" '$1 ~ k {s+=$2} END{printf "%d", s}'; }
counts() { local s; s=$(ethtool -S "$1"); echo "$(sum '^queue_[0-9]+_rx_cnt:$' "$s") $(sum '^queue_[0-9]+_tx_cnt:$' "$s")"; }
read -r ranrx rantx <<<"$(counts "$RAN")"
read -r oprx optx <<<"$(counts "$OP")"
if [ -n "${WAN_IP:-}" ]; then
  read -r wanrx wantx <<<"$(counts "$(ifof "$WAN_IP")")"
  oprx=$((oprx + wanrx)); optx=$((optx + wantx))
fi
echo "{\"ran_rx\":$ranrx,\"ran_tx\":$rantx,\"op_rx\":$oprx,\"op_tx\":$optx,\"mocn_drops\":$drops,\"cpu_busy_jiffies\":$cpu,\"cpu_idle_jiffies\":$idle,\"ncpu\":$ncpu}"
