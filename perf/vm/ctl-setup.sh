#!/usr/bin/env bash
set -euo pipefail
: "${PROTO:?}" "${MOCN:?}" "${MMES:?}" "${SIG:?}" "${UP:?}" "${GWS:?}" "${RADIOS:?}" "${GATEWAYS:?}" "${SESSIONS:?}"
read -r -a mmes <<<"$MMES"; read -r -a sig <<<"$SIG"; read -r -a up <<<"$UP"; read -r -a gws <<<"$GWS"
n=${#mmes[@]}
sudo install -m 0755 /tmp/perf/mocnperf /usr/local/bin/mocnperf
if [ "${STAGE:-cores}" = cores ]; then
for u in $(systemctl list-units --plain --no-legend 'mocnperf-*' | awk '{print $1}'); do sudo systemctl stop "$u"; done
sudo systemctl reset-failed 'mocnperf-*' 2>/dev/null || true
for k in $(seq 0 $((n - 1))); do
  ip -4 -o addr show | grep -q " ${mmes[$k]}/" || { echo "MME address ${mmes[$k]} missing" >&2; exit 1; }
  a=${sig[$k]}
  for _ in $(seq 1 "$RADIOS"); do
    sudo ip addr replace "$a/32" dev lo
    a=$(python3 -c 'import ipaddress,sys; print(ipaddress.ip_address(sys.argv[1]) + 1)' "$a")
  done
done
for k in $(seq 0 $((n - 1))); do
  plmn=001$(printf %02d $((k + 1)))
  sudo systemd-run -q --unit "mocnperf-core$k" /usr/local/bin/mocnperf core -listen ":$((7100 + k))" -sctp "${mmes[$k]}" \
    -gateways "${gws[$k]}" -count "$GATEWAYS" -plmn "$plmn" -no-reflect
done
exit 0
fi
for k in $(seq 0 $((n - 1))); do
  plmn=001$(printf %02d $((k + 1)))
  sudo systemd-run -q --unit "mocnperf-ran$k" /usr/local/bin/mocnperf ran -listen ":$((7200 + k))" -proto "$PROTO" -mocn "$MOCN" \
    -radios "${sig[$k]}" -user-plane "${up[$k]}" -count "$RADIOS" -sessions $((SESSIONS / n)) -plmn "$plmn" -window 16
done
for k in $(seq 0 $((n - 1))); do
  for _ in $(seq 300); do
    c=$(curl -sf "localhost:$((7200 + k))/sessions" | jq length 2>/dev/null || echo 0)
    [ "$c" = $((SESSIONS / n)) ] && break
    sleep 1
  done
  [ "$c" = $((SESSIONS / n)) ] || { sudo journalctl -u "mocnperf-ran$k" --no-pager | tail -20; exit 1; }
done
python3 - "$n" > /tmp/perf/sessions.json <<'PY'
import json, sys, urllib.request
get = lambda port: json.load(urllib.request.urlopen("http://localhost:%d/sessions" % port))
print(json.dumps([{"ran": get(7200 + k), "core": get(7100 + k)} for k in range(int(sys.argv[1]))]))
PY
python3 -c 'import json; d=json.load(open("/tmp/perf/sessions.json")); print("sessions:", " ".join("op%d ran=%d core=%d" % (k+1, len(g["ran"]), len(g["core"])) for k, g in enumerate(d)))'
