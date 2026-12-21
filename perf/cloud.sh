#!/usr/bin/env bash
set -euo pipefail
D=$(cd "$(dirname "$0")" && pwd)
ROOT=$(dirname "$D")
CLOUD=${CLOUD:?set CLOUD=aws}
SSH_KEY=${SSH_KEY:-$HOME/.ssh/id_ed25519}
PROTO=${PROTO:-s1}
SESSIONS=${SESSIONS:-10000}
TREX_CORES=${TREX_CORES:-40}
GO_VERSION=${GO_VERSION:-$(awk '/^go /{print $2}' "$ROOT/go.mod")}
BUILD=$D/.build

eval "$(terraform -chdir="$D/$CLOUD" output -json | python3 -c '
import json, shlex, sys
for k, v in json.load(sys.stdin).items():
    v = v["value"]
    print("%s=%s" % (k.upper(), shlex.quote(" ".join(v) if isinstance(v, list) else json.dumps(v) if isinstance(v, bool) else str(v))))
')"
read -r -a TREX_PUB <<<"$TREX_PUBLIC_IPS"
read -r -a TREX_RAN <<<"$TREX_RAN_IPS"
read -r -a TREX_OP <<<"$TREX_OP_IPS"

SSH_OPTS=(-i "$SSH_KEY" -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR -o ConnectTimeout=15 -o ServerAliveInterval=30)
host() {
  case $1 in
    mocn) echo "$MOCN_PUBLIC_IP" ;;
    ctl) echo "$CTL_PUBLIC_IP" ;;
    segw) echo "$SEGW_MGMT_IP" ;;
    trex) echo "${TREX_PUB[0]}" ;;
    trex[0-9]*) echo "${TREX_PUB[${1#trex}]}" ;;
    *) echo "unknown host $1" >&2; exit 1 ;;
  esac
}
opts() {
  local o=("${SSH_OPTS[@]}")
  [ "$1" = segw ] && o+=(-o "ProxyCommand=ssh ${SSH_OPTS[*]} -W %h:%p $SSH_USER@$CTL_PUBLIC_IP")
  printf '%s\0' "${o[@]}"
}
on() { local h o; h=$(host "$1"); mapfile -d '' o < <(opts "$1"); shift; ssh "${o[@]}" "$SSH_USER@$h" "$@"; }
put() { local h o; h=$(host "$1"); mapfile -d '' o < <(opts "$1"); shift; scp -q "${o[@]}" "$@" "$SSH_USER@$h:/tmp/perf/"; }
get() { local h; h=$(host "$1"); scp -q "${SSH_OPTS[@]}" "$SSH_USER@$h:$2" "$3"; }
gens() { seq 0 $(( ${#TREX_PUB[@]} - 1 )); }

wait_boot() {
  local extra=""
  [ "$IPSEC" = true ] && extra=segw
  for h in mocn ctl $extra $(gens | sed 's/^/trex/'); do
    until on "$h" "test -f /var/lib/perf-boot-done && mkdir -p /tmp/perf" 2>/dev/null; do sleep 10; done
  done
}

build() {
  mkdir -p "$BUILD"
  (cd "$ROOT" && git ls-files | tar -czf "$BUILD/src.tgz" -T -)
  put mocn "$BUILD/src.tgz"
  on mocn "set -e
    [ -x /usr/local/go/bin/go ] || { curl -fsSL https://go.dev/dl/go$GO_VERSION.linux-arm64.tar.gz | sudo tar -xz -C /usr/local; }
    rm -rf /tmp/perf/src && mkdir -p /tmp/perf/src && tar -xzf /tmp/perf/src.tgz -C /tmp/perf/src
    cd /tmp/perf/src && CGO_ENABLED=1 /usr/local/go/bin/go build -trimpath -o /tmp/perf/mocn ./cmd/mocn && CGO_ENABLED=1 /usr/local/go/bin/go build -trimpath -o /tmp/perf/mocnperf ./perf/cmd/mocnperf"
  get mocn /tmp/perf/mocnperf "$BUILD/mocnperf"
}

ipsec_up() {
  put mocn "$ROOT/ipsec/build.sh" "$ROOT/ipsec/strongswan.env" "$D/vm/strongswan.sh"
  on mocn "bash /tmp/perf/strongswan.sh && sudo tar -czf /tmp/perf/strongswan.tgz -C /tmp/perf/strongswan ."
  get mocn /tmp/perf/strongswan.tgz "$BUILD/strongswan.tgz"
  on segw "sudo touch /var/lib/perf-boot-done; mkdir -p /tmp/perf"
  put segw "$BUILD/strongswan.tgz" "$D/vm/segw-setup.sh"
  on segw "[ -x /usr/lib/ipsec/charon ] || { sudo tar -xzf /tmp/perf/strongswan.tgz -C / && sudo ldconfig; }; /usr/lib/ipsec/charon --version 2>&1 | head -1 || ldd /usr/lib/ipsec/charon | grep 'not found'"
  [ -f "$BUILD/psk" ] || head -c 24 /dev/urandom | base64 | tr -d '/+=' > "$BUILD/psk"
  on segw "MOCN_WAN=$MOCN_WAN_IP SEGW_ADDRS='$SEGW_ADDRS' MMES='$MMES' GWS='$GATEWAY_FIRST' INNER='$INNER_ADDRS' PSK=$(cat "$BUILD/psk") WAN_IP=$SEGW_WAN_IP OP_IP=$SEGW_OP_IP bash /tmp/perf/segw-setup.sh"
}

mocn_up() {
  local wan="" sec=""
  put mocn "$D/vm/mocn-setup.sh" "$D/vm/operators.sh" "$D/vm/counters.sh" "$D/vm/counters-server.sh"
  put ctl "$D/vm/ctl-setup.sh"
  if [ "$IPSEC" = true ]; then
    wan=$MOCN_WAN_IP
    sec="PSK=$(cat "$BUILD/psk") SEGW_ADDRS='$SEGW_ADDRS' INNER='$INNER_ADDRS' GWS='$GATEWAY_FIRST'"
  fi
  on mocn "MGMT_IP=$MOCN_MGMT_IP RAN_IP=$MOCN_RAN_IP OP_IP=$MOCN_OP_IP WAN_IP=$wan QDISC=${QDISC:-default} bash /tmp/perf/mocn-setup.sh"
  local env="PROTO=$PROTO MOCN=$MOCN_MGMT_IP MMES='$MMES' SIG='$RADIO_SIG_FIRST' UP='$RADIO_UP_FIRST' GWS='$GATEWAY_FIRST' RADIOS=$RADIOS_PER_TREX GATEWAYS=$GATEWAYS_PER_TREX SESSIONS=$SESSIONS"
  on ctl "STAGE=cores $env bash /tmp/perf/ctl-setup.sh"
  on mocn "MMES='$MMES' $sec bash /tmp/perf/operators.sh"
  on mocn "RAN_IP=$MOCN_RAN_IP OP_IP=$MOCN_OP_IP WAN_IP=$wan bash /tmp/perf/counters-server.sh >/dev/null"
  on ctl "STAGE=radios $env bash /tmp/perf/ctl-setup.sh"
  get ctl /tmp/perf/sessions.json "$BUILD/sessions.json"
  put trex0 "$BUILD/sessions.json"
}

setup() {
  wait_boot
  build
  put mocn "$D/vm/mocn-setup.sh" "$D/vm/operators.sh" "$D/vm/counters.sh" "$D/vm/counters-server.sh"
  put ctl "$BUILD/mocnperf" "$D/vm/ctl-setup.sh"
  for i in $(gens); do
    put "trex$i" "$D/vm/trex-setup.sh" "$D/vm/trex-start.sh" "$D/vm/bench.py" "$D/vm/sweep.sh"
    on "trex$i" "RAN_IP=${TREX_RAN[$i]} OP_IP=${TREX_OP[$i]} RAN_GW=$RAN_GATEWAY OP_GW=$OP_GATEWAY bash /tmp/perf/trex-setup.sh"
  done
  [ "$IPSEC" = true ] && ipsec_up
  mocn_up
  for i in $(gens); do on "trex$i" "bash /tmp/perf/trex-start.sh $TREX_CORES"; done
}

sweep() {
  [ $# -ge 2 ] || { echo "usage: cloud.sh sweep <subscriber-packet-size> <pps-per-direction>..." >&2; exit 1; }
  python3 - "$TREX_MGMT_IPS" "$TREX_RAN_IPS" "$TREX_OP_IPS" > "$BUILD/gens.json" <<'PY'
import json, sys
mgmt, ran, op = (a.split() for a in sys.argv[1:4])
print(json.dumps([{"server": m, "ran_ip": r, "op_ip": o} for m, r, o in zip(mgmt, ran, op)]))
PY
  put trex0 "$BUILD/gens.json"
  for i in $(gens); do on "trex$i" "bash /tmp/perf/trex-start.sh $TREX_CORES" >/dev/null & done
  wait
  on trex0 "MOCN=http://$MOCN_MGMT_IP:9100 TRIAL=${TRIAL:-10} DIRECTION=${DIRECTION:-both} LATENCY_PPS=${LATENCY_PPS:-0} LATENCY_BASELINE=${LATENCY_BASELINE:-0} bash /tmp/perf/sweep.sh $*"
}

cmd=${1:-}; shift || true
case $cmd in
  setup) setup "$@" ;;
  restart) mocn_up ;;
  ipsec) ipsec_up; mocn_up ;;
  sweep) sweep "$@" ;;
  ssh) h=${1:?usage: cloud.sh ssh <mocn|ctl|segw|trexN> [command]}; shift; on "$h" "$@" ;;
  *) echo "usage: CLOUD=aws cloud.sh <setup | restart | ipsec | sweep <size> <pps>... | ssh <mocn|ctl|segw|trexN> [cmd]>" >&2; exit 1 ;;
esac
