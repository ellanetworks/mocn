#!/usr/bin/env bash
set -euo pipefail
: "${MMES:?}"
API=localhost:5030/api/v1
PASS=$(head -c 24 /dev/urandom | base64 | tr -d '/+=')
TOKEN=$(curl -sf -X POST $API/init -H 'Content-Type: application/json' -d "{\"email\":\"perf@example.com\",\"password\":\"$PASS\"}" | jq -r .result.token)
echo "$TOKEN" > /tmp/perf/token
read -r -a segw <<<"${SEGW_ADDRS:-}"; read -r -a inner <<<"${INNER:-}"; read -r -a gws <<<"${GWS:-}"; read -r -a mmel <<<"$MMES"
k=0
for mme in $MMES; do
  ipsec=""
  if [ -n "${PSK:-}" ]; then
    ipsec=", \"ipsec\": {\"segw\": {\"address\": \"${segw[$k]}\"}, \"auth\": \"psk\", \"psk\": \"$PSK\", \"inner_addresses\": [\"${inner[$k]}\"], \"operator_networks\": [\"${mmel[$k]}/32\", \"${gws[$k]}/30\"]}"
  fi
  k=$((k + 1))
  plmn="{\"mcc\":\"001\",\"mnc\":\"$(printf %02d $k)\"}"
  curl -sf -X POST $API/operators -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' -d "{
    \"name\": \"op$k\", \"plmns\": [$plmn],
    \"global_enb_id\": {\"plmn\": $plmn, \"enb_id_type\": \"macro\", \"enb_id\": $k},
    \"global_gnb_id\": {\"plmn\": $plmn, \"gnb_id\": $k, \"bit_length\": 22},
    \"mmes\": [{\"tnl_addresses\": [\"$mme\"]}], \"amfs\": [{\"tnl_addresses\": [\"$mme\"]}],
    \"user_plane\": {\"aggregation\": true}$ipsec}" >/dev/null
done
for i in $(seq 1 $k); do
  for _ in $(seq 300); do
    s=$(curl -sf $API/operators/op$i -H "Authorization: Bearer $TOKEN" | jq -r .result.user_plane.status.state)
    [ "$s" = ready ] && break
    sleep 0.2
  done
  echo "op$i user plane: $s"
  [ "$s" = ready ]
done
